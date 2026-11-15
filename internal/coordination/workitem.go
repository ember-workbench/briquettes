package coordination

import (
	"strings"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/triage"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const (
	workflowName = "BriquettesWorkItem"
	// TaskQueue is shared by Briquettes's workflows and dispatch activities.
	TaskQueue               = "briquettes"
	stateQuery              = "work_item"
	triageBindingQuery      = "triage_binding"
	messageTriageUpdate     = "send_triage_message"
	completeWorkItemUpdate  = "complete_work_item"
	invalidRequestType      = "InvalidRequest"
	sendActivity            = "Send"
	activityTimeout         = 30 * time.Second
	activityScheduleTimeout = time.Minute
	dispatchAttempts        = 1
)

// WorkItemInput captures the ticket and expert binding at creation. Deployment
// changes do not redirect subsequent messages in an existing workflow.
type WorkItemInput struct {
	Item   workitems.WorkItem
	Triage config.AgentRef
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
	if err := workflow.SetQueryHandler(ctx, triageBindingQuery, func() (config.AgentRef, error) { return input.Triage, nil }); err != nil {
		return item, err
	}
	lock := workflow.NewMutex(ctx)
	if err := workflow.SetUpdateHandler(ctx, messageTriageUpdate, func(updateCtx workflow.Context, r triage.MessageRequest, caller workitems.Attribution, messageID string) (triage.MessageResponse, error) {
		if err := triage.ValidateMessage(r); err != nil {
			return triage.MessageResponse{}, invalid(err.Error())
		}
		if err := workitems.ValidateSession(caller); err != nil {
			return triage.MessageResponse{}, invalid(err.Error())
		}
		if err := lock.Lock(updateCtx); err != nil {
			return triage.MessageResponse{}, err
		}
		defer lock.Unlock()
		if item.Status != workitems.StatusOpen {
			return triage.MessageResponse{}, invalid("work item is completed")
		}
		session := item.Experts[workitems.TriageExpert]
		var ref kagent.TaskRef
		updateCtx = workflow.WithActivityOptions(updateCtx, workflow.GetActivityOptions(ctx))
		err := workflow.ExecuteActivity(updateCtx, sendActivity, kagent.SendRequest{Target: input.Triage, WorkItemID: item.ID, MessageID: messageID, Message: r.Message, SessionID: session.SessionID}).Get(updateCtx, &ref)
		if err != nil {
			return triage.MessageResponse{}, err
		}
		if strings.TrimSpace(ref.TaskID) == "" || strings.TrimSpace(ref.SessionID) == "" || (session.SessionID != "" && session.SessionID != ref.SessionID) {
			return triage.MessageResponse{}, invalid("invalid expert task or conversation reference")
		}
		session.SessionID = ref.SessionID
		session.Tasks = append(session.Tasks, workitems.ExpertTask{TaskID: ref.TaskID, Caller: caller})
		item.Experts[workitems.TriageExpert] = session
		workflow.GetLogger(ctx).Info("expert message accepted", "work_item_id", item.ID, "response_id", ref.TaskID)
		return triage.MessageResponse{ResponseID: ref.TaskID}, nil
	}); err != nil {
		return item, err
	}
	if err := workflow.SetUpdateHandler(ctx, completeWorkItemUpdate, func(updateCtx workflow.Context, r workitems.CompleteRequest, caller workitems.Attribution) (workitems.WorkItem, error) {
		if r.WorkItemID != item.ID {
			return item, invalid("work item identity mismatch")
		}
		if err := workitems.ValidateSummary(r.Summary); err != nil {
			return item, invalid(err.Error())
		}
		if err := workitems.ValidateSession(caller); err != nil {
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
		item.Summary = r.Summary
		workflow.GetLogger(ctx).Info("work item completed", "work_item_id", item.ID)
		return item, nil
	}); err != nil {
		return item, err
	}
	if err := workflow.Await(ctx, func() bool { return item.Status == workitems.StatusCompleted && workflow.AllHandlersFinished(ctx) }); err != nil {
		return item, err
	}
	return item, nil
}
