package coordination

import (
	"context"
	"log/slog"
	"time"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/sandboxes"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

const (
	deleteSandboxActivity        = "DeleteSandbox"
	sandboxCleanupTimeout        = 2 * time.Minute
	sandboxCleanupAttemptTimeout = 30 * time.Second
)

// SandboxDeleter confirms absence or completed deletion, returning an error while
// deletion remains pending or uncertain. Its caller owns retries and deadlines.
type SandboxDeleter interface {
	Delete(context.Context, string) error
}

// SandboxCleanupActivities performs cancellation-independent lifecycle I/O.
// The composition root owns Runtime and its connections.
type SandboxCleanupActivities struct {
	Runtime SandboxDeleter
}

// Delete confirms deletion once; Temporal retries only transient lifecycle errors.
func (a *SandboxCleanupActivities) Delete(ctx context.Context, workItemID, id string) error {
	ctx = logging.NewContext(ctx, slog.String(logging.WorkItemID, workItemID))
	err := a.Runtime.Delete(ctx, id)
	if err != nil && !kagent.RetryableLifecycle(err) {
		return temporal.NewNonRetryableApplicationError("sandbox deletion failed", sandboxOperationFailed, err)
	}
	if err == nil {
		slog.InfoContext(ctx, "sandbox deletion confirmed")
	}
	return err
}

func markSandboxDeleting(item *workitems.WorkItem) {
	if item.Sandbox == nil {
		return
	}
	switch item.Sandbox.Status {
	case sandboxes.StatusPreparing, sandboxes.StatusPrepared, sandboxes.StatusError:
		item.Sandbox.Status = sandboxes.StatusDeleting
		item.Sandbox.Error = ""
	}
}

func cleanupSandbox(ctx workflow.Context, item *workitems.WorkItem, state *sandboxPreparation) {
	if item.Sandbox == nil || item.Sandbox.Status == sandboxes.StatusDeleted {
		return
	}
	markSandboxDeleting(item)
	cleanupCtx, cancel := workflow.NewDisconnectedContext(ctx)
	defer cancel()
	logger := workflow.GetLogger(cleanupCtx)
	defer func() {
		logger.Info("sandbox cleanup finished", "work_item_id", item.ID, "status", item.Sandbox.Status)
	}()
	unconfirmed := func(message string) {
		item.Sandbox.Status = sandboxes.StatusError
		item.Sandbox.Error = message
	}
	// Preparation activities already have bounded schedule-to-close timeouts.
	// Wait for their final acknowledgments instead of racing deletion against them.
	err := workflow.Await(cleanupCtx, func() bool { return !state.Running })
	if err != nil {
		unconfirmed("Sandbox preparation did not settle; deletion was not attempted. Recorded expiration still applies.")
		return
	}
	if state.ID == "" {
		unconfirmed("Sandbox creation returned no identity; deletion was not attempted. Recorded expiration still applies.")
		return
	}
	// Schedule-to-close is recorded once in history, so retries and worker restarts
	// share this total budget rather than opening a fresh window per attempt.
	cleanupCtx = workflow.WithActivityOptions(cleanupCtx, activityOptions(sandboxCleanupAttemptTimeout, sandboxCleanupTimeout, true))
	err = workflow.ExecuteActivity(cleanupCtx, deleteSandboxActivity, item.ID, state.ID).Get(cleanupCtx, nil)
	if err != nil {
		logger.Warn("sandbox deletion unconfirmed", "work_item_id", item.ID, "error", err)
		unconfirmed("Sandbox deletion could not be confirmed within the cleanup policy. Recorded expiration still applies.")
		return
	}
	item.Sandbox.Status = sandboxes.StatusDeleted
}

func registerSandboxCleanup(reg Registry, runtime SandboxDeleter) {
	a := &SandboxCleanupActivities{Runtime: runtime}
	reg.RegisterActivityWithOptions(a.Delete, activity.RegisterOptions{Name: deleteSandboxActivity})
}
