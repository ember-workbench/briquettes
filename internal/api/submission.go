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
	"github.com/ember-workbench/briquettes/internal/orchestrator"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	workflowpb "go.temporal.io/api/workflow/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"
)

// DefaultExecutionTimeout bounds a run when deployment configuration omits a deadline.
const DefaultExecutionTimeout = 24 * time.Hour
const progressQueryTimeout = 3 * time.Second
const runPlanMemoKey = "plan_id"

// Submit validates and freezes a run before starting Temporal. Run ID is the
// Temporal Workflow ID; a valid duplicate acknowledges the original execution
// rather than replacing its inputs or restarting completed work.
func (runs *RunService) Submit(ctx context.Context, job Request) (Submission, error) {
	ctx = logging.Enrich(ctx, slog.String(logging.Workflow, job.Workflow))
	if runs.Repository == nil {
		return Submission{}, fmt.Errorf("run persistence unavailable")
	}
	if job.ID == "" {
		id, err := newRunID()
		if err != nil {
			return Submission{}, err
		}
		job.ID = id
	}
	if !execution.ValidID(job.ID) {
		return Submission{}, fmt.Errorf("%w: invalid run ID", ErrInvalidRun)
	}
	ctx = runLogContext(ctx, job.ID)
	ack := Submission{RunID: job.ID, StatusURL: wire.RunsPath + "/" + job.ID}
	saved, err := runs.Repository.Submission(ctx, job.ID)
	if errors.Is(err, history.ErrNotFound) {
		frozen, resolveErr := runs.prepareSubmission(ctx, job)
		if resolveErr != nil {
			return Submission{}, resolveErr
		}
		planID, idErr := newRunID()
		if idErr != nil {
			return Submission{}, idErr
		}
		ack.PlanID = planID
		timeout := runs.ExecutionTimeout
		if timeout == 0 {
			timeout = DefaultExecutionTimeout
		}
		saved, err = runs.Repository.SavePlanAndRun(ctx, execution.Plan{ID: planID, RepositoryID: job.RepositoryID, Workflow: job.Workflow, Inputs: job.Inputs}, frozen, timeout)
	}
	if err != nil {
		return Submission{}, &SubmissionError{Submission: ack, Cause: err}
	}
	ack.PlanID = saved.Plan.ID
	if saved.Confirmed {
		return ack, nil
	}
	_, err = runs.Client.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: saved.Snapshot.RunID, TaskQueue: orchestrator.TaskQueue, WorkflowIDReusePolicy: enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE, WorkflowExecutionErrorWhenAlreadyStarted: true, WorkflowExecutionTimeout: saved.Timeout, Memo: map[string]any{runPlanMemoKey: saved.Plan.ID}}, orchestrator.WorkflowName, saved.Snapshot)
	var duplicate *serviceerror.WorkflowExecutionAlreadyStarted
	if errors.As(err, &duplicate) {
		description, observeErr := runs.Client.DescribeWorkflowExecution(ctx, saved.Snapshot.RunID, "")
		if observeErr != nil {
			return Submission{}, &SubmissionError{Submission: ack, Cause: observeErr}
		}
		if !executionMatchesPlan(description.GetWorkflowExecutionInfo(), saved.Plan.ID) {
			return Submission{}, fmt.Errorf("%w: choose a new run ID", ErrRunConflict)
		}
	}
	if err != nil && !errors.As(err, &duplicate) {
		return Submission{}, &SubmissionError{Submission: ack, Cause: err}
	}
	if err := runs.Repository.ConfirmStart(ctx, job.ID); err != nil {
		return Submission{}, &SubmissionError{Submission: ack, Cause: err}
	}
	return ack, nil
}

func executionMatchesPlan(info *workflowpb.WorkflowExecutionInfo, expected string) bool {
	var actual string
	payload := info.GetMemo().GetFields()[runPlanMemoKey]
	return payload != nil && converter.GetDefaultDataConverter().FromPayload(payload, &actual) == nil && actual == expected
}

// SubmissionError keeps saved identities available when acceptance is uncertain.
type SubmissionError struct {
	Submission Submission
	Cause      error
}

func (e *SubmissionError) Error() string {
	return "run start could not be confirmed; retry using the same run ID"
}
func (e *SubmissionError) Unwrap() error { return e.Cause }

func (runs *RunService) prepareSubmission(ctx context.Context, job Request) (definition.Execution, error) {
	var empty definition.Execution
	if job.ID == "" {
		id, err := newRunID()
		if err != nil {
			return empty, err
		}
		job.ID = id
	}
	if !execution.ValidID(job.ID) {
		return empty, fmt.Errorf("%w: invalid run ID", ErrInvalidRun)
	}
	ctx = logging.Enrich(ctx, slog.String(logging.RunID, job.ID))
	slog.InfoContext(ctx, "resolving workflow", "repository_id", job.RepositoryID)
	if runs.Catalog == nil {
		return empty, fmt.Errorf("factory configuration unavailable")
	}
	execution, err := runs.Catalog.ResolveSubmission(job.ID, job.RepositoryID, job.Workflow, job.Inputs)
	if err != nil {
		return empty, fmt.Errorf("%w: %w", ErrInvalidRun, err)
	}
	return execution, nil
}

func (runs *RunService) progress(ctx context.Context, id string) *execution.Progress {
	progress := &execution.Progress{Stage: execution.ProgressStageQueued}
	ctx, cancel := context.WithTimeout(ctx, progressQueryTimeout)
	defer cancel()
	value, err := runs.Client.QueryWorkflow(ctx, id, "", orchestrator.StatusQuery)
	if err == nil {
		_ = value.Get(progress)
	}
	return progress
}
