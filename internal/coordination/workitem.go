package coordination

import (
	"strings"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/experts"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const (
	workflowName = "BriquettesWorkItem"
	// TaskQueue is shared by Briquettes's workflows and dispatch activities.
	TaskQueue                   = "briquettes"
	stateQuery                  = "work_item"
	expertResponseQuery         = "expert_response"
	messageExpertUpdate         = "send_expert_message"
	completeWorkItemUpdate      = "complete_work_item"
	requestCancellationUpdate   = "request_cancellation"
	invalidRequestType          = "InvalidRequest"
	createExpertSessionActivity = "CreateExpertSession"
	sendActivity                = "Send"
	activityTimeout             = 30 * time.Second
)

// WorkItemInput captures the ticket and expert binding at creation. Deployment
// changes do not redirect subsequent messages in an existing workflow.
type WorkItemInput struct {
	Item            workitems.WorkItem
	Experts         map[experts.Role]config.AgentRef
	SandboxTemplate *config.SandboxTemplateRef
}

func invalid(message string) error {
	return temporal.NewNonRetryableApplicationError(message, invalidRequestType, nil)
}

// WorkItemWorkflow retains the ticket, its owner, and expert requests.
// Message updates record requests before returning. Background activities dispatch
// requests and deliver notices. Explicit completion stops both operations.
// Sandbox cleanup is bounded and independent of the recorded item outcome.
// Cancellation retains canceled item state and attempts to stop active requests in all
// retained conversations before returning the cancellation error.
func WorkItemWorkflow(ctx workflow.Context, input WorkItemInput) (workitems.WorkItem, error) {
	item := input.Item
	if !workitems.ValidID(item.ID) || !workitems.ValidID(item.Foreman.SessionID) || strings.TrimSpace(item.Foreman.ActorID) == "" {
		return item, invalid("invalid work item identity or foreman binding")
	}
	if item.Experts == nil {
		item.Experts = map[string]workitems.ExpertSession{}
	}
	if err := workflow.SetQueryHandler(ctx, stateQuery, func() (workitems.WorkItem, error) { return item, nil }); err != nil {
		return item, err
	}
	if err := publishConversations(ctx, item); err != nil {
		return item, err
	}
	requests := make(map[string]*expertRequest)
	if err := workflow.SetQueryHandler(ctx, expertResponseQuery, func(role experts.Role, responseID string) (expertResponse, error) {
		request := requests[responseID]
		if request == nil || request.role != role {
			return expertResponse{}, nil
		}
		return request.outcome, nil
	}); err != nil {
		return item, err
	}
	sandboxState, err := registerSandbox(ctx, &item, input.SandboxTemplate)
	if err != nil {
		return item, err
	}
	dispatchLock := workflow.NewMutex(ctx)
	noticeLock := workflow.NewMutex(ctx)
	operationsCtx, cancelOperations := workflow.WithCancel(ctx)
	activeRequests := 0
	noticesStopped := false
	workflow.Go(operationsCtx, func(ctx workflow.Context) {
		defer func() { noticesStopped = true }()
		runResponseNotices(ctx, &item, noticeLock, requests)
	})
	if err := workflow.SetUpdateHandler(ctx, messageExpertUpdate, func(_ workflow.Context, role experts.Role, r experts.MessageRequest, caller workitems.Attribution, responseID string) (experts.MessageResponse, error) {
		target, ok := input.Experts[role]
		if !experts.ValidRole(role) || !ok {
			return experts.MessageResponse{}, invalid("unknown expert binding")
		}
		if err := experts.ValidateMessage(r); err != nil {
			return experts.MessageResponse{}, invalid(err.Error())
		}
		if err := workitems.ValidateOwner(item.Foreman, caller); err != nil {
			return experts.MessageResponse{}, invalid(err.Error())
		}
		if item.Status != workitems.StatusOpen || item.CancellationRequested {
			return experts.MessageResponse{}, invalid("work item is not open")
		}
		if !workitems.ValidID(responseID) || requests[responseID] != nil {
			return experts.MessageResponse{}, invalid("invalid or duplicate response ID")
		}
		if r.RequestID != "" {
			original := requests[r.RequestID]
			if original == nil || original.role != role || original.outcome.Ref.TaskID == "" {
				return experts.MessageResponse{}, invalid("unknown or unaccepted expert request")
			}
			activeRequests++
			workflow.Go(operationsCtx, func(ctx workflow.Context) {
				defer func() { activeRequests-- }()
				continuation := &expertRequest{role: role, outcome: original.outcome}
				dispatchExpertRequest(ctx, &item, dispatchLock, continuation, r.RequestID, r.Message, responseID)
				if continuation.outcome.Status != experts.StatusPending {
					deliverResponseNotice(ctx, item, noticeLock, role, r.RequestID, continuation.outcome, responseID)
				}
			})
			return experts.MessageResponse{RequestID: r.RequestID}, nil
		}
		request := &expertRequest{role: role, outcome: expertResponse{Status: experts.StatusPending, Target: target}}
		requests[responseID] = request
		session := item.Experts[string(role)]
		session.Requests = append(session.Requests, workitems.ExpertRequest{RequestID: responseID, Caller: caller})
		item.Experts[string(role)] = session
		activeRequests++
		workflow.Go(operationsCtx, func(ctx workflow.Context) {
			defer func() { activeRequests-- }()
			dispatchExpertRequest(ctx, &item, dispatchLock, request, responseID, r.Message)
			if ctx.Err() == nil && request.outcome.Status != experts.StatusPending {
				deliverResponseNotice(ctx, item, noticeLock, request.role, responseID, request.outcome)
			}
		})
		return experts.MessageResponse{RequestID: responseID}, nil
	}); err != nil {
		return item, err
	}
	if err := workflow.SetUpdateHandler(ctx, requestCancellationUpdate, func(_ workflow.Context) (workitems.WorkItem, error) {
		if item.Status != workitems.StatusOpen {
			return item, invalid("work item is not open")
		}
		item.CancellationRequested = true
		markSandboxCleanupPending(&item)
		return item, nil
	}); err != nil {
		return item, err
	}
	if err := workflow.SetUpdateHandler(ctx, completeWorkItemUpdate, func(_ workflow.Context, r workitems.CompleteRequest, caller workitems.Attribution) (workitems.WorkItem, error) {
		if err := workitems.ValidateSummary(r.Summary); err != nil {
			return item, invalid(err.Error())
		}
		if err := workitems.ValidateOwner(item.Foreman, caller); err != nil {
			return item, invalid(err.Error())
		}
		if item.Completion != nil {
			if item.Completion.Summary != r.Summary {
				return item, invalid("conflicting completion summary")
			}
			return item, nil
		}
		if item.Status != workitems.StatusOpen || item.CancellationRequested {
			return item, invalid("work item is not open")
		}
		item.Completion = &workitems.Completion{Summary: r.Summary, Caller: caller}
		item.Status = workitems.StatusCompleted
		markSandboxCleanupPending(&item)
		cancelOperations()
		if sandboxState.Cancel != nil {
			sandboxState.Cancel()
		}
		item.Summary = r.Summary
		workflow.GetLogger(ctx).Info("work item completed", "work_item_id", item.ID)
		return item, nil
	}); err != nil {
		return item, err
	}
	err = workflow.Await(ctx, func() bool {
		return workflow.AllHandlersFinished(ctx) && (item.CancellationRequested || item.Status == workitems.StatusCompleted && noticesStopped && activeRequests == 0)
	})
	if err == nil && item.CancellationRequested {
		err = temporal.NewCanceledError()
	}
	if err != nil {
		if temporal.IsCanceledError(err) {
			item.Status = workitems.StatusCanceled
			markSandboxCleanupPending(&item)
			cancelOperations()
			if sandboxState.Cancel != nil {
				sandboxState.Cancel()
			}
			cancelWorkItemRequests(ctx, &item, func() bool { return activeRequests == 0 && noticesStopped && !sandboxState.Running })
			cleanupSandbox(ctx, &item, sandboxState)
			workflow.GetLogger(ctx).Info("work item canceled", "work_item_id", item.ID)
		}
		return item, err
	}
	cleanupSandbox(ctx, &item, sandboxState)
	return item, nil
}
