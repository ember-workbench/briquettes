package coordination

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"

	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/sandboxes"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const sandboxOperationFailed = "SandboxOperationFailed"

// SandboxRuntime supplies only external operations required for repository preparation.
type SandboxRuntime interface {
	PrepareTools(context.Context, string) error
	Create(context.Context, sandboxes.CreateRequest) (sandboxes.RuntimeSandbox, error)
	Get(context.Context, string) (sandboxes.RuntimeSandbox, error)
	StartProcess(context.Context, string, sandboxes.StartRequest) (sandboxes.Process, error)
	ObserveProcess(context.Context, string, string) (sandboxes.Process, error)
}

// SandboxActivities owns preparation I/O; its composition root owns dependencies.
type SandboxActivities struct {
	Runtime SandboxRuntime
	Remote  Remote
}

// RegisterSandbox installs preparation activities on the same worker as work items.
func RegisterSandbox(reg Registry, runtime SandboxRuntime, remote Remote) {
	a := &SandboxActivities{Runtime: runtime, Remote: remote}
	reg.RegisterActivityWithOptions(a.Create, activity.RegisterOptions{Name: createSandboxActivity})
	reg.RegisterActivityWithOptions(a.StartClone, activity.RegisterOptions{Name: startCloneActivity})
	reg.RegisterActivityWithOptions(a.ObserveClone, activity.RegisterOptions{Name: observeCloneActivity})
	reg.RegisterActivityWithOptions(a.Notify, activity.RegisterOptions{Name: notifySandboxActivity})
}

// Create retries only transient lifecycle errors with the same persisted input.
func (a *SandboxActivities) Create(ctx context.Context, r sandboxes.CreateRequest) (sandboxes.RuntimeSandbox, error) {
	ctx = logging.NewContext(ctx, slog.String("sandbox_request_id", r.RequestID))
	box, err := a.Runtime.Create(ctx, r)
	if err != nil && !kagent.RetryableLifecycle(err) {
		return box, temporal.NewNonRetryableApplicationError("sandbox creation failed", sandboxOperationFailed, err)
	}
	if err == nil && (box.State == sandboxes.StatusPreparing || box.Operation != "") {
		return box, fmt.Errorf("sandbox creation is pending; retry same request")
	}
	if err == nil && (box.State != sandboxes.StatusReady || !box.ExpiresAt.After(time.Now())) {
		return box, temporal.NewNonRetryableApplicationError("sandbox unavailable or expired", sandboxOperationFailed, nil)
	}
	return box, err
}

// StartClone launches Git once; errors may leave a running clone and are not retried.
func (a *SandboxActivities) StartClone(ctx context.Context, id string, r workitems.Repository) (string, error) {
	if err := a.Runtime.PrepareTools(ctx, id); err != nil {
		return "", fmt.Errorf("install sandbox tools: %w", err)
	}
	p, err := a.Runtime.StartProcess(ctx, id, sandboxes.StartRequest{Command: []string{"git", "clone", "--branch", r.BaseBranch, "--", r.URL, sandboxes.CheckoutPath}, CWD: sandboxes.WorkspacePath, Env: map[string]string{"GIT_TERMINAL_PROMPT": "0"}})
	if err != nil {
		return "", fmt.Errorf("clone start not confirmed; it may have started: %w", err)
	}
	if p.ID == "" {
		return "", fmt.Errorf("clone start returned no process reference; it may have started")
	}
	return p.ID, nil
}

// ObserveClone follows a recorded clone process. A retry only observes that process.
func (a *SandboxActivities) ObserveClone(ctx context.Context, id, process string) error {
	box, err := a.Runtime.Get(ctx, id)
	if err != nil {
		return observationError(err)
	}
	if box.State != sandboxes.StatusReady || box.Operation != "" || !box.ExpiresAt.After(time.Now()) {
		return temporal.NewNonRetryableApplicationError("sandbox unavailable or expired", sandboxOperationFailed, nil)
	}
	p, err := a.Runtime.ObserveProcess(ctx, id, process)
	if err != nil {
		return observationError(err)
	}
	if p.ExitCode == nil || *p.ExitCode != 0 {
		return temporal.NewNonRetryableApplicationError("repository clone did not exit successfully", sandboxOperationFailed, nil)
	}
	return nil
}
func observationError(err error) error {
	if kagent.RetryableLifecycle(err) {
		return err
	}
	return temporal.NewNonRetryableApplicationError("clone observation failed", sandboxOperationFailed, err)
}

// Notify sends a sandbox outcome using a stable message ID for retryable delivery.
func (a *SandboxActivities) Notify(ctx context.Context, r kagent.ConversationNotice) (kagent.TaskRef, error) {
	ctx = logging.NewContext(ctx, slog.String(logging.WorkItemID, r.WorkItemID), slog.String("session_id", r.SessionID))
	ref, err := a.Remote.NotifyConversation(ctx, r)
	if err != nil && kagent.NoticeRetryable(err) {
		return ref, temporal.NewApplicationError("foreman is not ready to accept a message", conversationNotAccepted)
	}
	return ref, err
}
