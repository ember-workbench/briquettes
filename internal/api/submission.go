package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/operations"
	"github.com/ember-workbench/briquettes/internal/orchestrator"
	"github.com/ember-workbench/briquettes/internal/repositoryworkflow"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
)

// DefaultExecutionTimeout bounds a job when deployment configuration omits a deadline.
const DefaultExecutionTimeout = 24 * time.Hour
const progressQueryTimeout = 3 * time.Second

// Submit validates and freezes a job before starting Temporal. Job ID is the
// Temporal Workflow ID; a valid duplicate acknowledges the original execution
// rather than replacing its inputs or restarting completed work.
func (jobs *TemporalJobs) Submit(ctx context.Context, job Request) (Submission, error) {
	ctx = logging.Enrich(ctx, slog.String(logging.Workflow, job.Workflow))
	execution, err := jobs.prepareSubmission(ctx, job)
	if err != nil {
		return Submission{}, err
	}
	deadline := jobs.ExecutionTimeout
	if deadline == 0 {
		deadline = DefaultExecutionTimeout
	}
	_, err = jobs.Client.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: execution.JobID, TaskQueue: orchestrator.TaskQueue, WorkflowIDReusePolicy: enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE, WorkflowExecutionErrorWhenAlreadyStarted: true, WorkflowExecutionTimeout: deadline}, orchestrator.WorkflowName, execution)
	var duplicate *serviceerror.WorkflowExecutionAlreadyStarted
	if err != nil && !errors.As(err, &duplicate) {
		return Submission{}, err
	}
	return Submission{JobID: execution.JobID, StatusURL: wire.JobsPath + "/" + execution.JobID}, nil
}

func (jobs *TemporalJobs) prepareSubmission(ctx context.Context, job Request) (definition.Execution, error) {
	var empty definition.Execution
	if job.ID == "" {
		id, err := newJobID()
		if err != nil {
			return empty, err
		}
		job.ID = id
	}
	if !execution.ValidID(job.ID) {
		return empty, fmt.Errorf("%w: invalid job ID", ErrInvalidJob)
	}
	ctx = logging.Enrich(ctx, slog.String(logging.JobID, job.ID))
	if err := definition.ValidateLocator(job.Workflow, job.Inputs[operations.FieldRepository], job.Inputs[operations.FieldBaseBranch]); err != nil {
		return empty, fmt.Errorf("%w: %v", ErrInvalidJob, err)
	}
	loaded, err := jobs.Loader.Load(ctx, job.Inputs[operations.FieldRepository], job.Inputs[operations.FieldBaseBranch], job.Workflow)
	if err != nil {
		if errors.Is(err, repositoryworkflow.ErrInvalidSource) {
			return empty, fmt.Errorf("%w: %v", ErrInvalidJob, err)
		}
		return empty, err
	}
	execution, err := definition.Resolve(job.ID, job.Workflow, job.Inputs, loaded.Definition, loaded.Source, jobs.Workers)
	if err != nil {
		return empty, fmt.Errorf("%w: %v", ErrInvalidJob, err)
	}
	return execution, nil
}

func (jobs *TemporalJobs) progress(ctx context.Context, id string) *execution.Progress {
	progress := &execution.Progress{Stage: execution.ProgressStageQueued}
	ctx, cancel := context.WithTimeout(ctx, progressQueryTimeout)
	defer cancel()
	value, err := jobs.Client.QueryWorkflow(ctx, id, "", orchestrator.StatusQuery)
	if err == nil {
		_ = value.Get(progress)
	}
	return progress
}
