package coordination

import (
	"strings"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/experts"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const (
	workflowName = "BriquettesWorkItem"
	// TaskQueue is shared by Briquettes's workflows and dispatch activities.
	TaskQueue                   = "briquettes"
	stateQuery                  = "work_item"
	expertBindingQuery          = "expert_binding"
	messageExpertUpdate         = "send_expert_message"
	completeWorkItemUpdate      = "complete_work_item"
	invalidRequestType          = "InvalidRequest"
	createExpertSessionActivity = "CreateExpertSession"
	sendActivity                = "Send"
	activityTimeout             = 30 * time.Second
	activityScheduleTimeout     = time.Minute
	dispatchAttempts            = 1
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

// WorkItemWorkflow retains one ticket, its owner, and accepted expert references.
// A message update returns only after recording its references. A workflow mutex
// protects session creation across overlapping message/completion updates; expert
// execution remains asynchronous. Only explicit completion closes the item.
func WorkItemWorkflow(ctx workflow.Context, input WorkItemInput) (workitems.WorkItem, error) {
	item := input.Item
	if !workitems.ValidID(item.ID) || !workitems.ValidID(item.Foreman.SessionID) || strings.TrimSpace(item.Foreman.ActorID) == "" {
		return item, invalid("invalid work item identity or foreman binding")
	}
	if item.Experts == nil {
		item.Experts = map[string]workitems.ExpertSession{}
	}
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: activityTimeout, ScheduleToCloseTimeout: activityScheduleTimeout, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: dispatchAttempts}})
	if err := workflow.SetQueryHandler(ctx, stateQuery, func() (workitems.WorkItem, error) { return item, nil }); err != nil {
		return item, err
	}
	if err := workflow.SetQueryHandler(ctx, expertBindingQuery, func(role experts.Role) (config.AgentRef, error) {
		target, ok := input.Experts[role]
		if !ok || !experts.ValidRole(role) {
			return config.AgentRef{}, invalid("unknown expert binding")
		}
		return target, nil
	}); err != nil {
		return item, err
	}
	sandboxState, err := registerSandbox(ctx, &item, input.SandboxTemplate)
	if err != nil {
		return item, err
	}
	lock := workflow.NewMutex(ctx)
	if err := workflow.SetUpdateHandler(ctx, messageExpertUpdate, func(updateCtx workflow.Context, role experts.Role, r experts.MessageRequest, caller workitems.Attribution, messageID string) (experts.MessageResponse, error) {
		target, ok := input.Experts[role]
		if !experts.ValidRole(role) || !ok {
			return experts.MessageResponse{}, invalid("unknown expert binding")
		}
		if err := experts.ValidateMessage(r); err != nil {
			return experts.MessageResponse{}, invalid(err.Error())
		}
		if err := workitems.ValidateSession(caller); err != nil {
			return experts.MessageResponse{}, invalid(err.Error())
		}
		if err := lock.Lock(updateCtx); err != nil {
			return experts.MessageResponse{}, err
		}
		defer lock.Unlock()
		if item.Status != workitems.StatusOpen {
			return experts.MessageResponse{}, invalid("work item is completed")
		}
		session := item.Experts[string(role)]
		if session.SessionID == "" {
			createCtx := workflow.WithActivityOptions(updateCtx, workflow.ActivityOptions{StartToCloseTimeout: lifecycleAttemptTimeout, ScheduleToCloseTimeout: preparationTimeout, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 1}})
			if err := workflow.ExecuteActivity(createCtx, createExpertSessionActivity, target, item.ID+"/"+string(role)).Get(createCtx, &session.SessionID); err != nil {
				return experts.MessageResponse{}, err
			}
			if strings.TrimSpace(session.SessionID) == "" {
				return experts.MessageResponse{}, invalid("expert session identity missing")
			}
			session.Tasks = []workitems.ExpertTask{}
			item.Experts[string(role)] = session
		}
		var ref kagent.TaskRef
		updateCtx = workflow.WithActivityOptions(updateCtx, workflow.GetActivityOptions(ctx))
		err := workflow.ExecuteActivity(updateCtx, sendActivity, kagent.SendRequest{Target: target, WorkItemID: item.ID, MessageID: messageID, Message: r.Message, SessionID: session.SessionID}).Get(updateCtx, &ref)
		if err != nil {
			return experts.MessageResponse{}, err
		}
		if strings.TrimSpace(ref.TaskID) == "" || strings.TrimSpace(ref.SessionID) == "" || (session.SessionID != "" && session.SessionID != ref.SessionID) {
			return experts.MessageResponse{}, invalid("invalid expert task or conversation reference")
		}
		session.SessionID = ref.SessionID
		session.Tasks = append(session.Tasks, workitems.ExpertTask{TaskID: ref.TaskID, Caller: caller})
		item.Experts[string(role)] = session
		workflow.GetLogger(ctx).Info("expert message accepted", "work_item_id", item.ID, "response_id", ref.TaskID, "expert", string(role))
		return experts.MessageResponse{ResponseID: ref.TaskID}, nil
	}); err != nil {
		return item, err
	}
	if err := workflow.SetUpdateHandler(ctx, completeWorkItemUpdate, func(updateCtx workflow.Context, r workitems.CompleteRequest, caller workitems.Attribution) (workitems.WorkItem, error) {
		if err := workitems.ValidateSummary(r.Summary); err != nil {
			return item, invalid(err.Error())
		}
		if err := workitems.ValidateOwner(item.Foreman, caller); err != nil {
			return item, invalid(err.Error())
		}
		if err := lock.Lock(updateCtx); err != nil {
			return item, err
		}
		defer lock.Unlock()
		if item.Completion != nil {
			if item.Completion.Summary != r.Summary {
				return item, invalid("conflicting completion summary")
			}
			return item, nil
		}
		item.Completion = &workitems.Completion{Summary: r.Summary, Caller: caller}
		item.Status = workitems.StatusCompleted
		if sandboxState.Cancel != nil {
			sandboxState.Cancel()
		}
		item.Summary = r.Summary
		workflow.GetLogger(ctx).Info("work item completed", "work_item_id", item.ID)
		return item, nil
	}); err != nil {
		return item, err
	}
	if err := workflow.Await(ctx, func() bool {
		return item.Status == workitems.StatusCompleted && workflow.AllHandlersFinished(ctx) && !sandboxState.Running
	}); err != nil {
		return item, err
	}
	return item, nil
}
