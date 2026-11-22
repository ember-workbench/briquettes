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
		if item.Status != workitems.StatusOpen || item.Sandbox == nil {
			return sandboxes.Binding{}, invalid("sandbox is not available on this item")
		}
		member := false
		for _, expert := range item.Experts {
			if expert.SessionID == sessionID {
				member = true
				break
			}
		}
		if !member {
			return sandboxes.Binding{}, invalid("expert conversation is not recorded on this item")
		}
		return sandboxes.Binding{SandboxID: state.ID, CheckoutPath: sandboxes.CheckoutPath, Status: item.Sandbox.Status, ExpiresAt: item.Sandbox.ExpiresAt, Error: item.Sandbox.Error}, nil
	}); err != nil {
		return nil, err
	}

	err := workflow.SetUpdateHandler(ctx, requestSandboxUpdate, func(_ workflow.Context, caller workitems.Attribution) (sandboxes.RequestResponse, error) {
		if err := workitems.ValidateOwner(item.Foreman, caller); err != nil {
			return sandboxes.RequestResponse{}, invalid(err.Error())
		}
		if item.Status != workitems.StatusOpen {
			return sandboxes.RequestResponse{}, invalid("work item is completed")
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
	if item.Status != workitems.StatusOpen {
		item.Sandbox.Status = sandboxes.StatusFailed
		item.Sandbox.Error = "Work item completed before sandbox preparation started."
		return
	}
	deadline := workflow.Now(ctx).Add(preparationTimeout)
	options := func(attempt time.Duration, retry bool) workflow.Context {
		return workflow.WithActivityOptions(preparationCtx, activityOptions(attempt, max(time.Nanosecond, deadline.Sub(workflow.Now(ctx))), retry))
	}
	failure := "Sandbox creation did not finish successfully."
	var box sandboxes.RuntimeSandbox
	createCtx := options(lifecycleAttemptTimeout, true)
	err := workflow.ExecuteActivity(createCtx, createSandboxActivity, sandboxes.CreateRequest{RequestID: state.RequestID, Namespace: binding.Namespace, Template: binding.Template}).Get(ctx, &box)
	if err == nil {
		state.ID = box.ID
		expires := box.ExpiresAt
		item.Sandbox.ExpiresAt = &expires
		if box.State != sandboxes.StatusReady || box.Operation != "" || !box.ExpiresAt.After(workflow.Now(ctx)) {
			err = fmt.Errorf("sandbox unavailable or expired")
		}
	}
	if err == nil && (item.Status != workitems.StatusOpen || !workflow.Now(ctx).Before(deadline)) {
		err = fmt.Errorf("preparation no longer active")
	}
	if err == nil {
		failure = "Repository clone start was not confirmed; it may have started. It will not be started again automatically."
		cloneCtx := options(cloneStartTimeout, false)
		err = workflow.ExecuteActivity(cloneCtx, startCloneActivity, state.ID, item.Repository).Get(ctx, &state.CloneProcessID)
	}
	if err == nil && (item.Status != workitems.StatusOpen || !workflow.Now(ctx).Before(deadline)) {
		err = fmt.Errorf("preparation no longer active")
	}
	if err == nil {
		failure = "Repository clone did not finish successfully or could not be observed. It was not restarted."
		observeCtx := options(preparationTimeout, true)
		err = workflow.ExecuteActivity(observeCtx, observeCloneActivity, state.ID, state.CloneProcessID).Get(ctx, nil)
	}
	if err == nil && !box.ExpiresAt.After(workflow.Now(ctx)) {
		failure = "Sandbox expired before repository preparation completed."
		err = fmt.Errorf("sandbox expired")
	}
	if err == nil {
		item.Sandbox.Status = sandboxes.StatusReady
	} else {
		item.Sandbox.Status = sandboxes.StatusFailed
		if item.Status != workitems.StatusOpen {
			failure = "Work item completed during sandbox preparation."
		}
		item.Sandbox.Error = failure
		workflow.GetLogger(ctx).Warn("sandbox preparation failed", "work_item_id", item.ID, "error", err)
	}
	workflow.GetLogger(ctx).Info("sandbox preparation finished", "work_item_id", item.ID, "status", item.Sandbox.Status)
	retryDelay := retryInitialInterval
	for item.Status == workitems.StatusOpen && preparationCtx.Err() == nil {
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
		noticeCtx := workflow.WithActivityOptions(preparationCtx, activityOptions(cloneStartTimeout, cloneStartTimeout, false))
		err = workflow.ExecuteActivity(noticeCtx, notifySandboxActivity, notice).Get(preparationCtx, &state.Notification)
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
