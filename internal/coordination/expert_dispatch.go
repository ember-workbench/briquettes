package coordination

import (
	"errors"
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
	expertDispatchRejected = "ExpertDispatchRejected"
	busyDispatchMessage    = "The destination conversation is busy. This message was not accepted; try again when the conversation is available."
	expertDispatchAttempts = 3
	expertDispatchWindow   = time.Minute
)

type expertRequest struct {
	role    experts.Role
	outcome expertResponse
	events  map[string]bool
}

type expertResponse struct {
	Status string
	Error  string
	Target config.AgentRef
	Ref    kagent.TaskRef
}

func dispatchExpertRequest(ctx workflow.Context, item *workitems.WorkItem, lock workflow.Mutex, request *expertRequest, responseID, message string, continuationID ...string) {
	if err := lock.Lock(ctx); err != nil {
		request.outcome.Status = experts.StatusCanceled
		return
	}
	defer lock.Unlock()
	if ctx.Err() != nil {
		request.outcome.Status = experts.StatusCanceled
		return
	}
	session := item.Experts[string(request.role)]
	if session.SessionID == "" {
		createCtx := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
			StartToCloseTimeout: lifecycleAttemptTimeout, ScheduleToCloseTimeout: preparationTimeout,
			WaitForCancellation: true, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 1},
		})
		var sessionID string
		err := workflow.ExecuteActivity(createCtx, createExpertSessionActivity, request.outcome.Target, item.ID+"/"+string(request.role)).Get(ctx, &sessionID)
		if ctx.Err() != nil {
			request.outcome.Status = experts.StatusCanceled
			return
		}
		if err != nil || strings.TrimSpace(sessionID) == "" {
			request.outcome.Status = experts.StatusFailed
			workflow.GetLogger(ctx).Warn("expert request could not start a conversation", "work_item_id", item.ID, "request_id", responseID, "error", err)
			return
		}
		session = item.Experts[string(request.role)]
		session.SessionID = sessionID
		item.Experts[string(request.role)] = session
	}
	if err := publishConversations(ctx, *item); err != nil {
		request.outcome.Status = experts.StatusFailed
		workflow.GetLogger(ctx).Error("record expert conversation association", "error", err)
		return
	}
	send := kagent.SendRequest{
		Target: request.outcome.Target, WorkItemID: item.ID, MessageID: responseID, Message: message, SessionID: session.SessionID,
	}
	send.RequestID = responseID
	if len(continuationID) > 0 {
		send.TaskID = request.outcome.Ref.TaskID
		send.MessageID = continuationID[0]
	}
	// Once a send starts, retain its acceptance even if coordination is canceled.
	// The bounded disconnected scope lets cleanup stop the accepted request.
	sendCtx, cancelSend := workflow.NewDisconnectedContext(ctx)
	defer cancelSend()
	sendCtx = workflow.WithActivityOptions(sendCtx, workflow.ActivityOptions{
		StartToCloseTimeout: activityTimeout, ScheduleToCloseTimeout: expertDispatchWindow,
		WaitForCancellation: true, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 1},
	})
	for attempt := 0; attempt < expertDispatchAttempts; attempt++ {
		if ctx.Err() != nil {
			request.outcome.Status = experts.StatusCanceled
			return
		}
		var ref kagent.TaskRef
		err := workflow.ExecuteActivity(sendCtx, sendActivity, send).Get(sendCtx, &ref)
		if err == nil && strings.TrimSpace(ref.TaskID) != "" && ref.SessionID == session.SessionID {
			request.outcome.Error = ""
			request.outcome.Ref = ref
			workflow.GetLogger(ctx).Info("expert request accepted", "work_item_id", item.ID, "request_id", responseID, "expert", request.role)
			return
		}
		outcome := experts.StatusDispatchUnconfirmed
		var app *temporal.ApplicationError
		if errors.As(err, &app) {
			switch app.Type() {
			case conversationNotAccepted:
				outcome = experts.StatusFailed
				if attempt+1 < expertDispatchAttempts {
					if err := workflow.Sleep(ctx, retryInitialInterval); err != nil {
						request.outcome.Status = experts.StatusCanceled
						return
					}
					continue
				}
				request.outcome.Error = busyDispatchMessage
			case expertDispatchRejected:
				outcome = experts.StatusFailed
			}
		}
		request.outcome.Status = outcome
		workflow.GetLogger(ctx).Warn("expert request dispatch ended", "work_item_id", item.ID, "request_id", responseID, "status", request.outcome.Status, "error", err)
		return
	}
}
