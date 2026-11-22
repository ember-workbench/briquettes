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
	responseNoticeRetryMax        = 30 * time.Second
	responseNoticeRejected        = "ResponseNoticeRejected"
)

//go:embed prompts/response-notice.txt
var responseNoticeText string

var responseNoticeTemplate = template.Must(template.New(responseNoticeKey).Parse(responseNoticeText))

// ResponseReady carries the Briquettes request ID and provider references from a webhook.
type ResponseReady struct{ RequestID, ProviderTaskID, SessionID string }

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
		if request == nil || request.notified {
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
		request.notified = true
		deliverResponseNotice(ctx, *item, noticeLock, request.role, event.RequestID, "")
	}
}

func deliverResponseNotice(ctx workflow.Context, item workitems.WorkItem, noticeLock workflow.Mutex, role experts.Role, responseID, status string) {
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
		ResponseID          string
		Failed, Unconfirmed bool
	}{role, responseID, status == experts.StatusFailed, status == experts.StatusDispatchUnconfirmed})
	if err == nil {
		notice := kagent.ConversationNotice{WorkItemID: item.ID, SessionID: item.Foreman.SessionID, MessageID: responseID + "/" + responseNoticeKey, Message: body.String()}
		activityCtx := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
			StartToCloseTimeout: activityTimeout,
			WaitForCancellation: true,
			RetryPolicy:         &temporal.RetryPolicy{InitialInterval: retryInitialInterval, MaximumInterval: responseNoticeRetryMax},
		})
		err = workflow.ExecuteActivity(activityCtx, deliverResponseNoticeActivity, notice).Get(ctx, nil)
	}
	if err != nil && ctx.Err() == nil {
		workflow.GetLogger(ctx).Warn("response notice delivery failed", "work_item_id", item.ID, "response_id", responseID, "error", err)
	}
}
