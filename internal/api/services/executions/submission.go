package executions

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	workflowpb "go.temporal.io/api/workflow/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"

	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/logging"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/orchestrator"
	"github.com/ember-workbench/briquettes/internal/workflows/plans"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
)

// DefaultExecutionTimeout bounds an execution when deployment configuration omits a deadline.
const DefaultExecutionTimeout = 24 * time.Hour
const progressQueryTimeout = 3 * time.Second
const executionPlanMemoKey = "plan_id"

// Submit validates and freezes an execution before starting Temporal. Execution ID is the
// Temporal Workflow ID; a valid duplicate acknowledges the original execution
// rather than replacing its inputs or restarting completed work.
func (executions *Service) Submit(ctx context.Context, job Request) (Submission, error) {
	ctx = logging.Enrich(ctx, slog.String(logging.Workflow, job.Workflow))
	if executions.Repository == nil {
		return Submission{}, fmt.Errorf("execution persistence unavailable")
	}
	if job.ID == "" {
		id, err := newExecutionID()
		if err != nil {
			return Submission{}, err
		}
		job.ID = id
	}
	if !stepcontract.ValidID(job.ID) {
		return Submission{}, fmt.Errorf("%w: invalid execution ID", ErrInvalidExecution)
	}
	ctx = executionLogContext(ctx, job.ID)
	ack := Submission{ExecutionID: job.ID}
	saved, err := executions.Repository.Submission(ctx, job.ID)
	if errors.Is(err, events.ErrNotFound) {
		frozen, resolveErr := executions.prepareSubmission(ctx, job)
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
		saved, err = executions.Repository.SavePlanAndExecution(ctx, plans.Plan{ID: planID, RepositoryID: job.RepositoryID, Workflow: job.Workflow, Inputs: job.Inputs}, frozen, timeout)
	}
	if err != nil {
		return Submission{}, &SubmissionError{Submission: ack, Cause: err}
	}
	ack.PlanID = saved.Plan.ID
	if saved.Confirmed {
		return ack, nil
	}
	_, err = executions.Client.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: saved.Snapshot.ExecutionID, TaskQueue: orchestrator.TaskQueue, WorkflowIDReusePolicy: enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE, WorkflowExecutionErrorWhenAlreadyStarted: true, WorkflowExecutionTimeout: saved.Timeout, Memo: map[string]any{executionPlanMemoKey: saved.Plan.ID}}, orchestrator.WorkflowName, saved.Snapshot)
	var duplicate *serviceerror.WorkflowExecutionAlreadyStarted
	if errors.As(err, &duplicate) {
		description, observeErr := executions.Client.DescribeWorkflowExecution(ctx, saved.Snapshot.ExecutionID, "")
		if observeErr != nil {
			return Submission{}, &SubmissionError{Submission: ack, Cause: observeErr}
		}
		if !executionMatchesPlan(description.GetWorkflowExecutionInfo(), saved.Plan.ID) {
			return Submission{}, fmt.Errorf("%w: choose a new execution ID", ErrExecutionConflict)
		}
	}
	if err != nil && !errors.As(err, &duplicate) {
		return Submission{}, &SubmissionError{Submission: ack, Cause: err}
	}
	if err := executions.Repository.ConfirmStart(ctx, job.ID); err != nil {
		return Submission{}, &SubmissionError{Submission: ack, Cause: err}
	}
	return ack, nil
}

func executionMatchesPlan(info *workflowpb.WorkflowExecutionInfo, expected string) bool {
	var actual string
	payload := info.GetMemo().GetFields()[executionPlanMemoKey]
	return payload != nil && converter.GetDefaultDataConverter().FromPayload(payload, &actual) == nil && actual == expected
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

// Unwrap exposes the underlying persistence or Temporal error.
func (e *SubmissionError) Unwrap() error { return e.Cause }

func (executions *Service) prepareSubmission(ctx context.Context, job Request) (executionmodel.Snapshot, error) {
	var empty executionmodel.Snapshot
	if job.ID == "" {
		id, err := newExecutionID()
		if err != nil {
			return empty, err
		}
		job.ID = id
	}
	if !stepcontract.ValidID(job.ID) {
		return empty, fmt.Errorf("%w: invalid execution ID", ErrInvalidExecution)
	}
	ctx = logging.Enrich(ctx, slog.String(logging.ExecutionID, job.ID))
	slog.InfoContext(ctx, "resolving workflow", "repository_id", job.RepositoryID)
	if executions.Catalog == nil {
		return empty, fmt.Errorf("factory configuration unavailable")
	}
	execution, err := executions.Catalog.ResolveSubmission(job.ID, job.RepositoryID, job.Workflow, job.Inputs)
	if err != nil {
		return empty, fmt.Errorf("%w: %w", ErrInvalidExecution, err)
	}
	return execution, nil
}

func (executions *Service) progress(ctx context.Context, id string) *executionmodel.Progress {
	progress := &executionmodel.Progress{Stage: executionmodel.ProgressStageQueued}
	ctx, cancel := context.WithTimeout(ctx, progressQueryTimeout)
	defer cancel()
	value, err := executions.Client.QueryWorkflow(ctx, id, "", orchestrator.StatusQuery)
	if err == nil {
		_ = value.Get(progress)
	}
	return progress
}
