package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/logging"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
)

// RunService exposes factory operations backed by Temporal. HTTP and A2A share this service.
type RunService struct {
	Client           client.Client
	Catalog          *definition.Catalog
	ExecutionTimeout time.Duration
	Repository       SubmissionRepository
	Queries          *history.Queries
}

type SubmissionRepository interface {
	Submission(context.Context, string) (definition.SavedRun, error)
	SavePlanAndRun(context.Context, execution.Plan, definition.Execution, time.Duration) (definition.SavedRun, error)
	ConfirmStart(context.Context, string) error
}

// Status reads execution state and any completed result from Temporal.
func (runs *RunService) Status(ctx context.Context, id string) (Status, error) {
	ctx = runLogContext(ctx, id)
	status := Status{ID: id}
	if !execution.ValidID(id) {
		return status, fmt.Errorf("%w: invalid run ID", ErrInvalidRun)
	}
	if runs.Queries != nil {
		recorded, err := runs.Queries.Run(ctx, id)
		if errors.Is(err, history.ErrNotFound) {
			return status, ErrRunNotFound
		}
		if err != nil {
			return status, fmt.Errorf("read run: %w", err)
		}
		status = recorded
	}
	ctx, cancel := context.WithTimeout(ctx, runStatusTimeout)
	defer cancel()
	description, err := runs.Client.DescribeWorkflowExecution(ctx, id, "")
	if err != nil {
		if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
			return status, ctx.Err()
		}
		if status.PlanID != "" {
			return status, nil
		}
		return status, translateError(err)
	}
	if status.PlanID != "" && !executionMatchesPlan(description.GetWorkflowExecutionInfo(), status.PlanID) {
		status.State = history.StateFailed
		status.Error = ErrRunConflict.Error()
		return status, nil
	}
	switch description.WorkflowExecutionInfo.Status {
	case enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING, enumspb.WORKFLOW_EXECUTION_STATUS_CONTINUED_AS_NEW:
		status.State = history.StateRunning
		status.ExecutionProgress = runs.progress(ctx, id)
	case enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED:
		status.State = history.StateCompleted
		var result execution.Result
		if err := runs.Client.GetWorkflow(ctx, id, "").Get(ctx, &result); err != nil {
			slog.WarnContext(ctx, "run result unavailable", "error", err)
		} else {
			status.ExecutionResult = &result
		}
	case enumspb.WORKFLOW_EXECUTION_STATUS_FAILED:
		status.State = history.StateFailed
	case enumspb.WORKFLOW_EXECUTION_STATUS_CANCELED:
		status.State = history.StateCanceled
	case enumspb.WORKFLOW_EXECUTION_STATUS_TIMED_OUT:
		status.State = history.StateTimedOut
	case enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED:
		status.State = history.StateTerminated
	default:
		status.State = history.StateUnknown
	}
	if info := description.WorkflowExecutionInfo; info != nil {
		if info.StartTime != nil {
			value := info.StartTime.AsTime()
			status.StartedAt = &value
		}
		if info.CloseTime != nil {
			value := info.CloseTime.AsTime()
			status.ClosedAt = &value
		}
	}
	switch status.State {
	case history.StateFailed, history.StateCanceled, history.StateTimedOut, history.StateTerminated:
		status.Error = "Run " + status.State
	}
	return status, nil
}

const runStatusTimeout = 3 * time.Second

// Cancel requests cooperative cancellation of the identified execution.
func (runs *RunService) Cancel(ctx context.Context, id string) error {
	ctx = runLogContext(ctx, id)
	if !execution.ValidID(id) {
		return fmt.Errorf("%w: invalid run ID", ErrInvalidRun)
	}
	if runs.Queries != nil {
		recorded, err := runs.Queries.Run(ctx, id)
		if err != nil {
			if errors.Is(err, history.ErrNotFound) {
				return ErrRunNotFound
			}
			return err
		}
		description, err := runs.Client.DescribeWorkflowExecution(ctx, id, "")
		if err != nil {
			return translateError(err)
		}
		if !executionMatchesPlan(description.GetWorkflowExecutionInfo(), recorded.PlanID) {
			return ErrRunConflict
		}
	}
	return translateError(runs.Client.CancelWorkflow(ctx, id, ""))
}

// Health checks the Temporal connection used by job operations.
func (runs *RunService) Health(ctx context.Context) error {
	_, err := runs.Client.CheckHealth(ctx, &client.CheckHealthRequest{})
	return err
}

func translateError(err error) error {
	var missing *serviceerror.NotFound
	if errors.As(err, &missing) {
		return ErrRunNotFound
	}
	return err
}

func runLogContext(ctx context.Context, id string) context.Context {
	if execution.ValidID(id) {
		return logging.Enrich(ctx, slog.String(logging.RunID, id))
	}
	return ctx
}
