package coordination

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"text/template"
	"time"

	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/experts"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const (
	responseReadySignal           = "expert_response_ready"
	deliverResponseNoticeActivity = "DeliverResponseNotice"
	responseNoticeKey             = "response-notice"
	noticeRetryMax                = 30 * time.Second
	responseNoticeRejected        = "ResponseNoticeRejected"
)

//go:embed prompts/response-notice.txt
var responseNoticeText string

var responseNoticeTemplate = template.Must(template.New(responseNoticeKey).Parse(responseNoticeText))

// ResponseReady carries the Briquettes request ID and provider references from a webhook.
type ResponseReady struct{ RequestID, ProviderTaskID, SessionID, EventID string }

// RecordResponseReady submits a status notification to the owning workflow.
func (s *Service) RecordResponseReady(ctx context.Context, id string, event ResponseReady) error {
	if !workitems.ValidID(id) || !workitems.ValidID(event.RequestID) {
		return workitems.ErrNotFound
	}
	if event.ProviderTaskID == "" || event.SessionID == "" {
		return workitems.ErrInvalid
	}
	if err := s.Client.SignalWorkflow(ctx, workflowID(id), "", responseReadySignal, event); err != nil {
		var closed *serviceerror.NotFound
		if errors.As(err, &closed) {
			return nil
		}
		return publicError(ctx, err)
	}
	return nil
}

func runResponseNotices(ctx workflow.Context, item *workitems.WorkItem, noticeLock workflow.Mutex, requests map[string]*expertRequest) {
	signals := workflow.GetSignalChannel(ctx, responseReadySignal)
	for {
		var event ResponseReady
		selector := workflow.NewSelector(ctx)
		selector.AddReceive(ctx.Done(), func(workflow.ReceiveChannel, bool) {})
		selector.AddReceive(signals, func(ch workflow.ReceiveChannel, _ bool) { ch.Receive(ctx, &event) })
		selector.Select(ctx)
		if ctx.Err() != nil {
			return
		}
		request := requests[event.RequestID]
		if request == nil || request.events[event.EventID] {
			continue
		}
		// A fast expert can finish before the dispatch result is recorded.
		if err := workflow.Await(ctx, func() bool {
			return request.outcome.Ref.TaskID != "" || request.outcome.Status != experts.StatusPending
		}); err != nil {
			return
		}
		ref := request.outcome.Ref
		if ref.TaskID != event.ProviderTaskID || ref.SessionID != event.SessionID {
			continue
		}
		if request.events == nil {
			request.events = map[string]bool{}
		}
		request.events[event.EventID] = true
		deliverResponseNotice(ctx, *item, noticeLock, request.role, event.RequestID, expertResponse{}, event.EventID)
	}
}

func deliverResponseNotice(ctx workflow.Context, item workitems.WorkItem, noticeLock workflow.Mutex, role experts.Role, responseID string, outcome expertResponse, eventID ...string) {
	if err := noticeLock.Lock(ctx); err != nil {
		return
	}
	defer noticeLock.Unlock()
	if ctx.Err() != nil {
		return
	}

	var body bytes.Buffer
	err := responseNoticeTemplate.Execute(&body, struct {
		Role                experts.Role
		RequestID           string
		Failed, Unconfirmed bool
		Error               string
	}{role, responseID, outcome.Status == experts.StatusFailed, outcome.Status == experts.StatusDispatchUnconfirmed, outcome.Error})
	if err == nil {
		noticeID := responseID + "/" + responseNoticeKey
		if len(eventID) > 0 && eventID[0] != "" {
			noticeID += "/" + eventID[0]
		}
		notice := kagent.ConversationNotice{WorkItemID: item.ID, SessionID: item.Foreman.SessionID, MessageID: noticeID, Message: body.String()}
		retryDelay := retryInitialInterval
		for ctx.Err() == nil {
			_, err = sendConversationNotice(ctx, deliverResponseNoticeActivity, notice)
			if err == nil {
				break
			}
			var app *temporal.ApplicationError
			if errors.As(err, &app) && app.NonRetryable() {
				break
			}
			if sleepErr := workflow.Sleep(ctx, retryDelay); sleepErr != nil {
				break
			}
			retryDelay = min(retryDelay*2, noticeRetryMax)
		}
	}
	if err != nil && ctx.Err() == nil {
		workflow.GetLogger(ctx).Warn("response notice delivery failed", "work_item_id", item.ID, "request_id", responseID, "error", err)
	}
}

// sendConversationNotice lets one bounded send settle after cancellation, so
// conversation cleanup cannot miss a request still being accepted. Retry waits
// remain in the caller's cancelable scope and never start another send afterward.
func sendConversationNotice(ctx workflow.Context, name string, notice kagent.ConversationNotice) (kagent.TaskRef, error) {
	if ctx.Err() != nil {
		return kagent.TaskRef{}, ctx.Err()
	}
	sendCtx, cancel := workflow.NewDisconnectedContext(ctx)
	defer cancel()
	sendCtx = workflow.WithActivityOptions(sendCtx, workflow.ActivityOptions{
		StartToCloseTimeout: activityTimeout, ScheduleToCloseTimeout: activityTimeout,
		RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 1},
	})
	var ref kagent.TaskRef
	err := workflow.ExecuteActivity(sendCtx, name, notice).Get(sendCtx, &ref)
	return ref, err
}
