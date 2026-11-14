package coordination

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

const (
	invocationIDFormat       = "%s-invocation-%d"
	delegationIDFormat       = "%s-delegation-%d"
	maxAgentInvocations      = 5
	invocationLimitErrorType = "InvocationLimitExceeded"
	workflowName             = "BriquettesWorkItem"
	// TaskQueue is the shared Temporal queue for coordination and its activities.
	TaskQueue               = "briquettes"
	stateQuery              = "work_item"
	callbackSignal          = "invocation_changed"
	invalidRequestType      = "InvalidRequest"
	prepareActivity         = "Prepare"
	sendActivity            = "Send"
	taskActivity            = "Task"
	activityTimeout         = 30 * time.Second
	activityScheduleTimeout = time.Minute
	activityAttempts        = 1
	callbackPath            = "/api/work-items/%s/callbacks/%s"
)

// Input captures one workflow's initial work item, agent bindings, and callback
// base URL. Provider configuration stays separate from the public Item, and
// changes to deployment configuration do not alter an existing workflow's input.
type Input struct {
	Item            workitems.WorkItem
	Foreman         config.AgentRef
	Agents          map[string]config.AgentRef
	CallbackBaseURL string
}

// Notification is a callback hint identifying an application invocation and
// its provider task and conversation. It contains no trusted application result.
type Notification struct{ InvocationID, TaskID, ContextID string }

// Only one invocation is active: each foreman turn returns one action.
type invocation struct {
	ID           string
	Target       config.AgentRef
	DelegationID string
	Message      string
}

func invalid(message string) error {
	return temporal.NewNonRetryableApplicationError(message, invalidRequestType, nil)
}

// Workflow coordinates one work item through sequential agent invocations.
// Each foreman turn returns one delegate or complete decision. The workflow
// waits durably for callback signals between activities, validates fetched
// answers, and attaches reports before continuing the foreman conversation.
// A bounded invocation budget prevents unending delegation loops; uncertain
// sends and technical failures surface without automatic resubmission.
func Workflow(ctx workflow.Context, input Input) (workitems.WorkItem, error) {
	item := input.Item
	if item.Delegations == nil {
		item.Delegations = []workitems.Delegation{}
	}
	if !workitems.ValidID(item.ID) {
		return item, invalid("invalid work-item ID")
	}
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: activityTimeout, ScheduleToCloseTimeout: activityScheduleTimeout, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: activityAttempts}})
	if err := workflow.SetQueryHandler(ctx, stateQuery, func() (workitems.WorkItem, error) { return item, nil }); err != nil {
		return item, err
	}
	var options []kagent.AgentOption
	if err := workflow.ExecuteActivity(ctx, prepareActivity, input).Get(ctx, &options); err != nil {
		return item, err
	}
	initial, err := json.Marshal(struct {
		Instructions    string               `json:"instructions"`
		WorkItem        workitems.WorkItem   `json:"work_item"`
		AvailableAgents []kagent.AgentOption `json:"available_agents"`
	}{foremanInstructions, item, options})
	if err != nil {
		return item, err
	}
	dispatched := 0
	nextID := func() string { return fmt.Sprintf(invocationIDFormat, item.ID, dispatched+1) }
	current := invocation{ID: nextID(), Target: input.Foreman, Message: string(initial)}
	var foremanContext string
	signals := workflow.GetSignalChannel(ctx, callbackSignal)
	for {
		if dispatched >= maxAgentInvocations {
			return item, temporal.NewNonRetryableApplicationError(fmt.Sprintf("work item reached its limit of %d agent invocations", maxAgentInvocations), invocationLimitErrorType, nil)
		}
		callback := strings.TrimRight(input.CallbackBaseURL, "/") + fmt.Sprintf(callbackPath, url.PathEscape(item.ID), url.PathEscape(current.ID))
		request := kagent.SendRequest{WorkItemID: item.ID, Target: current.Target, InvocationID: current.ID, Message: current.Message, CallbackURL: callback}
		if current.DelegationID == "" {
			request.ContextID = foremanContext
		}
		// Replaying recorded Sends reconstructs the budget after worker restarts.
		dispatched++
		var ref kagent.TaskRef
		if err := workflow.ExecuteActivity(ctx, sendActivity, request).Get(ctx, &ref); err != nil {
			return item, err
		}
		if current.DelegationID == "" {
			foremanContext = ref.ContextID
		}
		for {
			if err := workflow.Await(ctx, func() bool { return signals.Len() > 0 }); err != nil {
				return item, err
			}
			var notification Notification
			signals.ReceiveAsync(&notification)
			if notification.InvocationID != current.ID {
				continue
			}
			if notification.TaskID != ref.TaskID || notification.ContextID != ref.ContextID {
				workflow.GetLogger(ctx).Warn("ignoring callback identity mismatch", logging.WorkItemID, item.ID, logging.InvocationID, current.ID)
				continue
			}
			var snapshot kagent.TaskSnapshot
			if err := workflow.ExecuteActivity(ctx, taskActivity, kagent.TaskRequest{WorkItemID: item.ID, InvocationID: current.ID, Target: current.Target, Ref: ref}).Get(ctx, &snapshot); err != nil {
				return item, err
			}
			if !snapshot.Done {
				continue
			}
			// The completed fetch activity is durable before applying its application
			// result and scheduling the next, separate Send activity.
			if current.DelegationID == "" {
				decision, err := workitems.DecodeForemanResult(snapshot.Result)
				if err != nil {
					return item, temporal.NewNonRetryableApplicationError("invalid foreman result", invalidRequestType, err)
				}
				switch decision.Action {
				case workitems.ActionComplete:
					item.Status = workitems.StatusCompleted
					item.Summary = decision.Summary
					workflow.GetLogger(ctx).Info("work item completed", logging.WorkItemID, item.ID)
					return item, nil
				case workitems.ActionDelegate:
					target, ok := input.Agents[decision.Agent]
					if !ok {
						return item, invalid("foreman selected an unavailable agent")
					}
					id := fmt.Sprintf(delegationIDFormat, item.ID, len(item.Delegations)+1)
					current = invocation{ID: nextID(), Target: target, DelegationID: id, Message: reportInstructions + "\n\n" + decision.Instructions}
					item.Delegations = append(item.Delegations, workitems.Delegation{ID: id, InvocationID: current.ID, Agent: decision.Agent, Instructions: decision.Instructions, Status: workitems.AssignmentOutstanding})
				}
			} else {
				report, err := workitems.DecodeReport(snapshot.Result)
				if err != nil {
					return item, temporal.NewNonRetryableApplicationError("invalid researcher result", invalidRequestType, err)
				}
				entry := &item.Delegations[len(item.Delegations)-1]
				entry.Result = &report
				entry.Status = workitems.AssignmentCompleted
				body, err := json.Marshal(item)
				if err != nil {
					return item, err
				}
				current = invocation{ID: nextID(), Target: input.Foreman, Message: string(body)}
			}
			break
		}
	}
}
