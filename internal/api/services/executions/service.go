package executions

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/logging"
	workflowcatalog "github.com/ember-workbench/briquettes/internal/workflows/catalog"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/plans"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
)

// Engine runs application execution commands and returns live observations.
type Engine interface {
	Start(context.Context, executionmodel.SavedExecution) error
	Observe(context.Context, string, string) (executionmodel.Execution, error)
	Cancel(context.Context, string, string) error
	Health(context.Context) error
}

// Service exposes application submission, status and cancellation behavior.
type Service struct {
	Engine           Engine
	Catalog          *workflowcatalog.Catalog
	ExecutionTimeout time.Duration
	Repository       SubmissionRepository
	Queries          ExecutionReader
}

// SubmissionRepository persists prepared submissions atomically and records confirmed starts.
type SubmissionRepository interface {
	Submission(context.Context, string) (executionmodel.SavedExecution, error)
	SavePlanAndExecution(context.Context, plans.Plan, executionmodel.Snapshot, time.Duration) (executionmodel.SavedExecution, error)
	ConfirmStart(context.Context, string) error
}

// Status combines retained application facts with the current engine observation.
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
	observed, err := executions.Engine.Observe(ctx, id, status.PlanID)
	if err != nil {
		if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
			return status, ctx.Err()
		}
		if errors.Is(err, ErrExecutionConflict) && status.PlanID != "" {
			status.State = events.StateFailed
			status.Error = ErrExecutionConflict.Error()
			return status, nil
		}
		if status.PlanID != "" {
			return status, nil
		}
		return status, err
	}
	if observed.ObservationScope != "" {
		status.ObservationScope = observed.ObservationScope
	}
	status.State = observed.State
	if observed.Error != "" {
		status.Error = observed.Error
	}
	if observed.ExecutionProgress != nil {
		status.ExecutionProgress = observed.ExecutionProgress
	}
	if observed.ExecutionResult != nil {
		status.ExecutionResult = observed.ExecutionResult
	}
	if observed.StartedAt != nil {
		status.StartedAt = observed.StartedAt
	}
	if observed.ClosedAt != nil {
		status.ClosedAt = observed.ClosedAt
	}
	return status, nil
}

// Cancel requests cooperative cancellation of the identified execution.
func (executions *Service) Cancel(ctx context.Context, id string) error {
	ctx = executionLogContext(ctx, id)
	if !stepcontract.ValidID(id) {
		return fmt.Errorf("%w: invalid execution ID", ErrInvalidExecution)
	}
	planID := ""
	if executions.Queries != nil {
		recorded, err := executions.Queries.Execution(ctx, id)
		if errors.Is(err, events.ErrNotFound) {
			return ErrExecutionNotFound
		}
		if err != nil {
			return err
		}
		planID = recorded.PlanID
	}
	return executions.Engine.Cancel(ctx, id, planID)
}

// Health checks the engine connection used by execution operations.
func (executions *Service) Health(ctx context.Context) error { return executions.Engine.Health(ctx) }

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
