package api

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/repositoryworkflow"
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
func (jobs *TemporalJobs) Submit(ctx context.Context, job contracts.Job) (contracts.Submission, error) {
	execution, err := jobs.prepareSubmission(ctx, job)
	if err != nil {
		return contracts.Submission{}, err
	}
	deadline := jobs.ExecutionTimeout
	if deadline == 0 {
		deadline = DefaultExecutionTimeout
	}
	_, err = jobs.Client.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: execution.JobID, TaskQueue: contracts.OrchestratorQueue, WorkflowIDReusePolicy: enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE, WorkflowExecutionErrorWhenAlreadyStarted: true, WorkflowExecutionTimeout: deadline}, contracts.WorkflowName, execution)
	var duplicate *serviceerror.WorkflowExecutionAlreadyStarted
	if err != nil && !errors.As(err, &duplicate) {
		return contracts.Submission{}, err
	}
	return contracts.Submission{JobID: execution.JobID, StatusURL: "/jobs/" + execution.JobID}, nil
}

func (jobs *TemporalJobs) prepareSubmission(ctx context.Context, job contracts.Job) (contracts.Execution, error) {
	var empty contracts.Execution
	if job.ID == "" {
		id, err := contracts.NewJobID()
		if err != nil {
			return empty, err
		}
		job.ID = id
	}
	if !contracts.ValidJobID(job.ID) {
		return empty, fmt.Errorf("%w: invalid job ID", contracts.ErrInvalidJob)
	}
	if err := definition.ValidateLocator(job); err != nil {
		return empty, fmt.Errorf("%w: %v", contracts.ErrInvalidJob, err)
	}
	loaded, err := jobs.Loader.Load(ctx, job.Inputs[contracts.FieldRepository], job.Inputs[contracts.FieldBaseBranch], job.Workflow)
	if err != nil {
		if errors.Is(err, repositoryworkflow.ErrInvalidSource) {
			return empty, fmt.Errorf("%w: %v", contracts.ErrInvalidJob, err)
		}
		return empty, err
	}
	execution, err := definition.Resolve(job, loaded.Definition, loaded.Source, jobs.Workers)
	if err != nil {
		return empty, fmt.Errorf("%w: %v", contracts.ErrInvalidJob, err)
	}
	return execution, nil
}

func (jobs *TemporalJobs) progress(ctx context.Context, id string) *contracts.ExecutionProgress {
	progress := &contracts.ExecutionProgress{Stage: contracts.ProgressStageQueued}
	ctx, cancel := context.WithTimeout(ctx, progressQueryTimeout)
	defer cancel()
	value, err := jobs.Client.QueryWorkflow(ctx, id, "", contracts.StatusQuery)
	if err == nil {
		_ = value.Get(progress)
	}
	return progress
}
