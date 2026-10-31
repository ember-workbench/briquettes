package workspaceflow

import (
	"errors"
	"fmt"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

const (
	setupSuffix             = "workspace-setup"
	saveSuffix              = "workspace-save"
	cleanupSuffix           = "workspace-cleanup"
	managerMaxAttempts      = 3
	ManagerHeartbeatTimeout = 10 * time.Second
)

// Execute owns the workspace lifecycle without taking over business execution.
// The callback schedules the existing Temporal activity on the selected target.
func Execute(ctx workflow.Context, request Request, run func(workflow.Context, Target) (steps.Result, error)) (Result, error) {
	return execute(ctx, ctx, request, run)
}

// Setup can be canceled without canceling collection or releasing the reservation.
func execute(ctx, setup workflow.Context, request Request, run func(workflow.Context, Target) (steps.Result, error)) (Result, error) {
	var result Result
	if run == nil || request.ActivityID == "" || request.ManagerOptions.TaskQueue == "" {
		return result, fmt.Errorf("workspace lifecycle requires a business callback, activity ID and manager queue")
	}
	if request.ManagerOptions.StartToCloseTimeout <= 0 || request.ManagerOptions.ScheduleToCloseTimeout <= 0 {
		return result, fmt.Errorf("workspace lifecycle requires bounded manager activity timeouts")
	}
	var target Target
	if err := workflow.ExecuteActivity(managerContext(setup, request, setupSuffix), SetupActivity, request.Setup).Get(setup, &target); err != nil {
		return result, err
	}
	if target.ID == "" || target.Queue == "" || target.Endpoint == "" || target.Generation == "" {
		return result, fmt.Errorf("workspace setup returned an incomplete worker target")
	}
	var businessErr error
	result.Output, businessErr = run(ctx, target)
	result.businessErr = businessErr
	if errors.Is(businessErr, workflow.ErrSessionFailed) {
		return result, businessErr
	}

	// An activity error does not cancel its workflow. Explicit cancellation does;
	// give collection its own bounded activity context in that case.
	collection := ctx
	if ctx.Err() != nil {
		var cancel workflow.CancelFunc
		collection, cancel = workflow.NewDisconnectedContext(ctx)
		defer cancel()
	}
	// Earlier Save results retain their original Run IDs when a reset replays
	// them. Record this value at the Save boundary so only new work after the
	// reset uses the replacement run's identity.
	var copyRunID string
	if err := workflow.SideEffect(collection, func(ctx workflow.Context) any {
		return workflow.GetInfo(ctx).WorkflowExecution.RunID
	}).Get(&copyRunID); err != nil {
		return result, err
	}
	input := SaveInput{
		Output: result.Output, BusinessFailed: businessErr != nil,
		Invocation: request.Setup.Invocation,
		Group:      request.Setup.Group,
		RunID:      copyRunID,
		Target:     target,
	}
	if err := workflow.ExecuteActivity(managerContext(collection, request, saveSuffix), SaveActivity, input).Get(collection, &result.Saved); err != nil {
		if businessErr != nil {
			workflow.GetLogger(collection).Error("Workspace collection failed after business failure", "execution_id", input.Invocation.ExecutionID, "step_id", input.Invocation.StepID, "error", err)
			return result, businessErr
		}
		return result, err
	}
	if result.Saved.ExecutionID != input.Invocation.ExecutionID || result.Saved.Group != input.Group || result.Saved.RunID != input.RunID || result.Saved.StepID != input.Invocation.StepID || result.Saved.Visit != input.Invocation.Visit {
		return result, fmt.Errorf("workspace save returned a copy for a different invocation")
	}
	cleanup := CleanupInput{Target: target, Saved: result.Saved}
	cleanupErr := workflow.ExecuteActivity(managerContext(collection, request, cleanupSuffix), CleanupActivity, cleanup).Get(collection, nil)
	if businessErr != nil {
		if cleanupErr != nil {
			workflow.GetLogger(collection).Error("Workspace cleanup failed after business failure", "execution_id", input.Invocation.ExecutionID, "step_id", input.Invocation.StepID, "error", cleanupErr)
		}
		return result, businessErr
	}
	return result, cleanupErr
}

func managerContext(ctx workflow.Context, request Request, suffix string) workflow.Context {
	options := request.ManagerOptions
	if options.HeartbeatTimeout == 0 {
		options.HeartbeatTimeout = ManagerHeartbeatTimeout
	}
	if options.RetryPolicy == nil {
		options.RetryPolicy = &temporal.RetryPolicy{MaximumAttempts: managerMaxAttempts}
	}
	options.ActivityID = request.ActivityID + steps.ActivityIDSeparator + suffix
	options.WaitForCancellation = true
	return workflow.WithActivityOptions(ctx, options)
}
