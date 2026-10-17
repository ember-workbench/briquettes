package api

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/ember-workbench/briquettes/internal/contracts"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
)

// Submit validates and freezes a job before starting Temporal. Job ID is the
// Temporal Workflow ID; a valid duplicate acknowledges the original execution
// rather than replacing its inputs or restarting completed work.
func (jobs *TemporalJobs) Submit(ctx context.Context, job contracts.Job) (contracts.Submission, error) {
	execution, err := jobs.prepareSubmission(job)
	if err != nil {
		return contracts.Submission{}, fmt.Errorf("%w: %v", contracts.ErrInvalidJob, err)
	}
	deadline := jobs.ExecutionTimeout
	if deadline == 0 {
		deadline = 24 * time.Hour
	}
	_, err = jobs.Client.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: execution.JobID, TaskQueue: contracts.OrchestratorQueue, WorkflowIDReusePolicy: enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE, WorkflowExecutionErrorWhenAlreadyStarted: true, WorkflowExecutionTimeout: deadline}, contracts.WorkflowName, execution)
	var duplicate *serviceerror.WorkflowExecutionAlreadyStarted
	if err != nil && !errors.As(err, &duplicate) {
		return contracts.Submission{}, err
	}
	return contracts.Submission{JobID: execution.JobID, StatusURL: "/jobs/" + execution.JobID}, nil
}

func (jobs *TemporalJobs) prepareSubmission(job contracts.Job) (contracts.Execution, error) {
	var empty contracts.Execution
	var err error
	if job.ID == "" {
		job.ID, err = contracts.NewJobID()
		if err != nil {
			return empty, err
		}
	}
	name := job.Workflow
	if name == "" {
		name = jobs.DefaultWorkflow
	}
	if name == "" {
		return empty, fmt.Errorf("no default workflow configured")
	}
	declared, ok := jobs.Catalog.Workflow(name)
	if !ok {
		return empty, fmt.Errorf("unknown workflow %q", name)
	}
	inputs := maps.Clone(job.Inputs)
	if inputs == nil {
		inputs = map[string]string{}
	}
	_, hasTask := declared.Inputs["task"]
	_, taskSupplied := inputs["task"]
	if hasTask && !taskSupplied && job.MessageText != "" {
		inputs["task"] = job.MessageText
	}

	execution, err := jobs.Catalog.Resolve(job.ID, name, inputs)
	if err != nil {
		return empty, err
	}

	return execution, nil
}

func (jobs *TemporalJobs) progress(ctx context.Context, id string) *contracts.ExecutionProgress {
	progress := &contracts.ExecutionProgress{Stage: "queued"}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	value, err := jobs.Client.QueryWorkflow(ctx, id, "", contracts.StatusQuery)
	if err == nil {
		_ = value.Get(progress)
	}
	return progress
}
