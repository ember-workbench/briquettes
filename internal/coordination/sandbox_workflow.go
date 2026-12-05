package coordination

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"strings"
	"text/template"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/sandboxes"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const (
	requestSandboxUpdate    = "request_sandbox"
	sandboxBindingQuery     = "sandbox_binding"
	createSandboxActivity   = "CreateSandbox"
	startCloneActivity      = "StartSandboxClone"
	observeCloneActivity    = "ObserveSandboxClone"
	notifySandboxActivity   = "NotifySandboxOutcome"
	preparationTimeout      = 10 * time.Minute
	lifecycleAttemptTimeout = 2 * time.Minute
	cloneStartTimeout       = 30 * time.Second
	retryInitialInterval    = time.Second
	retryMaximumInterval    = 10 * time.Second
	conversationNotAccepted = "ConversationNotAccepted"
)

//go:embed prompts/sandbox-*.txt
var sandboxNotices embed.FS

type sandboxPreparation struct {
	ID, RequestID, CloneProcessID string
	Notification                  kagent.TaskRef
	NotificationError             string
	Running                       bool
	Cancel                        workflow.CancelFunc
}

func activityOptions(attempt, total time.Duration, retry bool) workflow.ActivityOptions {
	policy := &temporal.RetryPolicy{MaximumAttempts: 1}
	if retry {
		policy = &temporal.RetryPolicy{InitialInterval: retryInitialInterval, MaximumInterval: retryMaximumInterval}
	}
	return workflow.ActivityOptions{StartToCloseTimeout: min(attempt, total), ScheduleToCloseTimeout: total, RetryPolicy: policy, WaitForCancellation: true}
}
func registerSandbox(ctx workflow.Context, item *workitems.WorkItem, binding *config.SandboxTemplateRef) (*sandboxPreparation, error) {
	state := &sandboxPreparation{RequestID: item.ID + "/sandbox"}
	if err := workflow.SetQueryHandler(ctx, sandboxBindingQuery, func(sessionID string) (sandboxes.Binding, error) {
		if (item.Status != workitems.StatusOpen || item.CancellationRequested) || item.Sandbox == nil {
			return sandboxes.Binding{}, invalid("sandbox is not available on this item")
		}
		if !sandboxConversation(*item, sessionID) {
			return sandboxes.Binding{}, invalid("conversation is not recorded on this item")
		}
		return sandboxes.Binding{SandboxID: state.ID, CheckoutPath: sandboxes.CheckoutPath, Status: item.Sandbox.Status, ExpiresAt: item.Sandbox.ExpiresAt, Error: item.Sandbox.Error}, nil
	}); err != nil {
		return nil, err
	}

	err := workflow.SetUpdateHandler(ctx, requestSandboxUpdate, func(_ workflow.Context, caller workitems.Attribution) (sandboxes.RequestResponse, error) {
		if err := workitems.ValidateOwner(item.Foreman, caller); err != nil {
			return sandboxes.RequestResponse{}, invalid(err.Error())
		}
		if item.Status != workitems.StatusOpen || item.CancellationRequested {
			return sandboxes.RequestResponse{}, invalid("work item is not open")
		}
		if binding == nil {
			return sandboxes.RequestResponse{}, invalid("repository has no sandbox template")
		}
		if item.Sandbox == nil {
			item.Sandbox = &workitems.Sandbox{Status: sandboxes.StatusPreparing}
			state.Running = true
			preparationCtx, cancel := workflow.WithCancel(ctx)
			state.Cancel = cancel
			workflow.Go(preparationCtx, func(runCtx workflow.Context) {
				defer func() { state.Running = false }()
				prepareSandbox(runCtx, runCtx, item, binding, state)
			})
		}
		return sandboxes.RequestResponse{Status: item.Sandbox.Status, Error: item.Sandbox.Error}, nil
	})
	return state, err
}
func prepareSandbox(ctx, preparationCtx workflow.Context, item *workitems.WorkItem, binding *config.SandboxTemplateRef, state *sandboxPreparation) {
	if item.Status != workitems.StatusOpen || item.CancellationRequested {
		item.Sandbox.Status = sandboxes.StatusFailed
		item.Sandbox.Error = "Work item completed before sandbox preparation started."
		return
	}
	deadline := workflow.Now(ctx).Add(preparationTimeout)
	// Let each active attempt settle, including a late creation identity. Stop
	// retries and subsequent steps through preparationCtx between attempts.
	settleCtx, cancelSettle := workflow.NewDisconnectedContext(ctx)
	defer cancelSettle()
	preparationActive := func() bool {
		return item.Status == workitems.StatusOpen && !item.CancellationRequested && preparationCtx.Err() == nil
	}
	runActivity := func(attempt time.Duration, retry bool, name string, result any, args ...any) error {
		delay := retryInitialInterval
		for {
			if !preparationActive() {
				return fmt.Errorf("preparation no longer active")
			}
			remaining := deadline.Sub(workflow.Now(settleCtx))
			if remaining <= 0 {
				return fmt.Errorf("sandbox preparation deadline exceeded")
			}
			attemptCtx := workflow.WithActivityOptions(settleCtx, activityOptions(attempt, remaining, false))
			err := workflow.ExecuteActivity(attemptCtx, name, args...).Get(settleCtx, result)
			var app *temporal.ApplicationError
			permanent := errors.As(err, &app) && app.NonRetryable()
			if err == nil || !retry || permanent || temporal.IsCanceledError(err) {
				return err
			}
			if err = workflow.Sleep(preparationCtx, min(delay, max(time.Nanosecond, deadline.Sub(workflow.Now(settleCtx))))); err != nil {
				return err
			}
			delay = min(delay*2, retryMaximumInterval)
		}
	}
	failure := "Sandbox creation did not finish successfully."
	var box sandboxes.RuntimeSandbox
	var err error
	for {
		err = runActivity(
			lifecycleAttemptTimeout, true, createSandboxActivity, &box,
			sandboxes.CreateRequest{RequestID: state.RequestID, Namespace: binding.Namespace, Template: binding.Template},
		)
		if err != nil {
			break
		}
		state.ID = box.ID
		expires := box.ExpiresAt
		item.Sandbox.ExpiresAt = &expires
		if !preparationActive() {
			err = fmt.Errorf("preparation no longer active")
			break
		}
		if !workflow.Now(ctx).Before(deadline) || !box.ExpiresAt.After(workflow.Now(ctx)) || box.ID == "" {
			err = fmt.Errorf("sandbox unavailable or expired")
			break
		}
		if box.State == sandboxes.StatusPreparing || box.Operation != "" {
			err = workflow.Sleep(preparationCtx, retryInitialInterval)
			if err != nil {
				break
			}
			continue
		}
		if box.State != sandboxes.StatusReady {
			err = fmt.Errorf("sandbox unavailable")
		}
		break
	}
	if err == nil {
		failure = "Repository clone start was not confirmed; it may have started. It will not be started again automatically."
		err = runActivity(cloneStartTimeout, false, startCloneActivity, &state.CloneProcessID, state.ID, item.Repository)
	}
	if err == nil && (!preparationActive() || !workflow.Now(ctx).Before(deadline)) {
		err = fmt.Errorf("preparation no longer active")
	}
	if err == nil {
		failure = "Repository clone did not finish successfully or could not be observed. It was not restarted."
		err = runActivity(preparationTimeout, true, observeCloneActivity, nil, state.ID, state.CloneProcessID)
	}
	if err == nil && !preparationActive() {
		err = fmt.Errorf("preparation no longer active")
	}
	if err == nil && !box.ExpiresAt.After(workflow.Now(ctx)) {
		failure = "Sandbox expired before repository preparation completed."
		err = fmt.Errorf("sandbox expired")
	}
	if err == nil {
		item.Sandbox.Status = sandboxes.StatusReady
	} else {
		item.Sandbox.Status = sandboxes.StatusFailed
		if item.Status != workitems.StatusOpen || item.CancellationRequested {
			failure = "Work item completed during sandbox preparation."
		}
		item.Sandbox.Error = failure
		workflow.GetLogger(ctx).Warn("sandbox preparation failed", "work_item_id", item.ID, "error", err)
	}
	workflow.GetLogger(ctx).Info("sandbox preparation finished", "work_item_id", item.ID, "status", item.Sandbox.Status)
	retryDelay := retryInitialInterval
	for item.Status == workitems.StatusOpen && !item.CancellationRequested && preparationCtx.Err() == nil {
		if item.Sandbox.Status == sandboxes.StatusReady && !box.ExpiresAt.After(workflow.Now(ctx)) {
			item.Sandbox.Status = sandboxes.StatusFailed
			item.Sandbox.Error = "Sandbox expired before its readiness message could be delivered."
		}
		message, renderErr := sandboxNotice(item)
		if renderErr != nil {
			state.NotificationError = boundedError(renderErr)
			return
		}
		notice := kagent.ConversationNotice{WorkItemID: item.ID, SessionID: item.Foreman.SessionID, MessageID: item.ID + "/sandbox-outcome/" + item.Sandbox.Status, Message: message}
		state.Notification, err = sendConversationNotice(preparationCtx, notifySandboxActivity, notice)
		if err == nil {
			state.NotificationError = ""
			return
		}
		state.NotificationError = boundedError(err)
		var app *temporal.ApplicationError
		if !temporal.IsTimeoutError(err) && (!errors.As(err, &app) || app.Type() != conversationNotAccepted) {
			break
		}
		if err = workflow.Sleep(preparationCtx, retryDelay); err != nil {
			break
		}
		retryDelay = min(retryDelay*2, noticeRetryMax)
	}
	if state.NotificationError != "" {
		workflow.GetLogger(ctx).Warn("sandbox outcome notification not confirmed", "work_item_id", item.ID, "error", state.NotificationError)
	}
}

func boundedError(err error) string {
	value := strings.ToValidUTF8(err.Error(), "?")
	if len(value) > sandboxes.MaxErrorBytes {
		value = value[:sandboxes.MaxErrorBytes]
	}
	return strings.ToValidUTF8(value, "?")
}
func sandboxNotice(item *workitems.WorkItem) (string, error) {
	path := "prompts/sandbox-" + item.Sandbox.Status + ".txt"
	body, err := sandboxNotices.ReadFile(path)
	if err != nil {
		return "", err
	}
	t, err := template.New(path).Parse(string(body))
	if err != nil {
		return "", err
	}
	var out bytes.Buffer
	err = t.Execute(&out, item)
	return out.String(), err
}
