package executions

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"

	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/logging"
	workflowcatalog "github.com/ember-workbench/briquettes/internal/workflows/catalog"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/plans"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
)

// Service exposes factory operations backed by Temporal. HTTP and A2A share this service.
type Service struct {
	Client           client.Client
	Catalog          *workflowcatalog.Catalog
	ExecutionTimeout time.Duration
	Repository       SubmissionRepository
	Queries          ExecutionReader
}

// SubmissionRepository persists prepared submissions atomically and records confirmed Temporal starts.
type SubmissionRepository interface {
	Submission(context.Context, string) (executionmodel.SavedExecution, error)
	SavePlanAndExecution(context.Context, plans.Plan, executionmodel.Snapshot, time.Duration) (executionmodel.SavedExecution, error)
	ConfirmStart(context.Context, string) error
}

// Status reads execution state and any completed result from Temporal.
func (executions *Service) Status(ctx context.Context, id string) (executionmodel.Execution, error) {
	ctx = executionLogContext(ctx, id)
	status := executionmodel.Execution{ID: id}
	if !stepcontract.ValidID(id) {
		return status, fmt.Errorf("%w: invalid execution ID", ErrInvalidExecution)
	}
	if executions.Queries != nil {
		recorded, err := executions.Queries.Execution(ctx, id)
		if errors.Is(err, events.ErrNotFound) {
			return status, ErrExecutionNotFound
		}
		if err != nil {
			return status, fmt.Errorf("read execution: %w", err)
		}
		status = recorded
	}
	ctx, cancel := context.WithTimeout(ctx, executionStatusTimeout)
	defer cancel()
	description, err := executions.Client.DescribeWorkflowExecution(ctx, id, "")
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
		status.State = events.StateFailed
		status.Error = ErrExecutionConflict.Error()
		return status, nil
	}
	switch description.WorkflowExecutionInfo.Status {
	case enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING, enumspb.WORKFLOW_EXECUTION_STATUS_CONTINUED_AS_NEW:
		status.State = events.StateRunning
		status.ExecutionProgress = executions.progress(ctx, id)
	case enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED:
		status.State = events.StateCompleted
		var result executionmodel.Result
		if err := executions.Client.GetWorkflow(ctx, id, "").Get(ctx, &result); err != nil {
			slog.WarnContext(ctx, "execution result unavailable", "error", err)
		} else {
			status.ExecutionResult = &result
		}
	case enumspb.WORKFLOW_EXECUTION_STATUS_FAILED:
		status.State = events.StateFailed
	case enumspb.WORKFLOW_EXECUTION_STATUS_CANCELED:
		status.State = events.StateCanceled
	case enumspb.WORKFLOW_EXECUTION_STATUS_TIMED_OUT:
		status.State = events.StateTimedOut
	case enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED:
		status.State = events.StateTerminated
	default:
		status.State = events.StateUnknown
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
	case events.StateFailed, events.StateCanceled, events.StateTimedOut, events.StateTerminated:
		status.Error = "Execution " + status.State
	}
	return status, nil
}

const executionStatusTimeout = 3 * time.Second

// Cancel requests cooperative cancellation of the identified execution.
func (executions *Service) Cancel(ctx context.Context, id string) error {
	ctx = executionLogContext(ctx, id)
	if !stepcontract.ValidID(id) {
		return fmt.Errorf("%w: invalid execution ID", ErrInvalidExecution)
	}
	if executions.Queries != nil {
		recorded, err := executions.Queries.Execution(ctx, id)
		if err != nil {
			if errors.Is(err, events.ErrNotFound) {
				return ErrExecutionNotFound
			}
			return err
		}
		description, err := executions.Client.DescribeWorkflowExecution(ctx, id, "")
		if err != nil {
			return translateError(err)
		}
		if !executionMatchesPlan(description.GetWorkflowExecutionInfo(), recorded.PlanID) {
			return ErrExecutionConflict
		}
	}
	return translateError(executions.Client.CancelWorkflow(ctx, id, ""))
}

// Health checks the Temporal connection used by execution operations.
func (executions *Service) Health(ctx context.Context) error {
	_, err := executions.Client.CheckHealth(ctx, &client.CheckHealthRequest{})
	return err
}

func translateError(err error) error {
	var missing *serviceerror.NotFound
	if errors.As(err, &missing) {
		return ErrExecutionNotFound
	}
	return err
}

func executionLogContext(ctx context.Context, id string) context.Context {
	if stepcontract.ValidID(id) {
		return logging.Enrich(ctx, slog.String(logging.ExecutionID, id))
	}
	return ctx
}

// ExecutionReader reads retained execution state for status and cancellation decisions.
type ExecutionReader interface {
	Execution(context.Context, string) (executionmodel.Execution, error)
}
