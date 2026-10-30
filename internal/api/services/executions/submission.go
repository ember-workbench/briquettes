package executions

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/logging"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/plans"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
)

// DefaultExecutionTimeout bounds an execution when deployment configuration omits a deadline.
const DefaultExecutionTimeout = 24 * time.Hour

// Submit validates and freezes an execution before starting it. A valid duplicate
// acknowledges the original execution without replacing inputs or restarting completed work.
func (executions *Service) Submit(ctx context.Context, request Request) (Submission, error) {
	ctx = logging.Enrich(ctx, slog.String(logging.Workflow, request.Workflow))
	if executions.Repository == nil {
		return Submission{}, fmt.Errorf("execution persistence unavailable")
	}
	if request.ID == "" {
		id, err := newExecutionID()
		if err != nil {
			return Submission{}, err
		}
		request.ID = id
	}
	if !stepcontract.ValidID(request.ID) {
		return Submission{}, fmt.Errorf("%w: invalid execution ID", ErrInvalidExecution)
	}
	ctx = executionLogContext(ctx, request.ID)
	ack := Submission{ExecutionID: request.ID}
	saved, err := executions.Repository.Submission(ctx, request.ID)
	if errors.Is(err, events.ErrNotFound) {
		frozen, resolveErr := executions.prepareSubmission(ctx, request)
		if resolveErr != nil {
			return Submission{}, resolveErr
		}
		planID, idErr := newExecutionID()
		if idErr != nil {
			return Submission{}, idErr
		}
		ack.PlanID = planID
		timeout := executions.ExecutionTimeout
		if timeout == 0 {
			timeout = DefaultExecutionTimeout
		}
		saved, err = executions.Repository.SavePlanAndExecution(ctx, plans.Plan{ID: planID, RepositoryID: request.RepositoryID, Workflow: request.Workflow, Inputs: request.Inputs}, frozen, timeout)
	}
	if err != nil {
		return Submission{}, &SubmissionError{Submission: ack, Cause: err}
	}
	ack.PlanID = saved.Plan.ID
	if saved.Confirmed {
		return ack, nil
	}
	if err := executions.Engine.Start(ctx, saved); err != nil {
		if errors.Is(err, ErrExecutionConflict) {
			return Submission{}, err
		}
		return Submission{}, &SubmissionError{Submission: ack, Cause: err}
	}
	if err := executions.Repository.ConfirmStart(ctx, request.ID); err != nil {
		return Submission{}, &SubmissionError{Submission: ack, Cause: err}
	}
	return ack, nil
}

// SubmissionError keeps saved identities available when acceptance is uncertain.
type SubmissionError struct {
	Submission Submission
	Cause      error
}

// Error describes an uncertain start and the required same-execution-ID retry.
func (e *SubmissionError) Error() string {
	return "execution start could not be confirmed; retry using the same execution ID"
}

// Unwrap exposes the underlying persistence or engine error.
func (e *SubmissionError) Unwrap() error { return e.Cause }

func (executions *Service) prepareSubmission(ctx context.Context, request Request) (executionmodel.Snapshot, error) {
	var empty executionmodel.Snapshot
	if request.ID == "" {
		id, err := newExecutionID()
		if err != nil {
			return empty, err
		}
		request.ID = id
	}
	if !stepcontract.ValidID(request.ID) {
		return empty, fmt.Errorf("%w: invalid execution ID", ErrInvalidExecution)
	}
	ctx = logging.Enrich(ctx, slog.String(logging.ExecutionID, request.ID))
	slog.InfoContext(ctx, "resolving workflow", "repository_id", request.RepositoryID)
	if executions.Catalog == nil {
		return empty, fmt.Errorf("factory configuration unavailable")
	}
	execution, err := executions.Catalog.ResolveSubmission(request.ID, request.RepositoryID, request.Workflow, request.Inputs)
	if err != nil {
		return empty, fmt.Errorf("%w: %w", ErrInvalidExecution, err)
	}
	return execution, nil
}
