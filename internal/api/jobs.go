package api

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"example.com/software-factory/internal/contracts"
	"example.com/software-factory/internal/definition"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
)

// TemporalJobs exposes factory operations backed by Temporal. HTTP and A2A share this service.
type TemporalJobs struct {
	Client           client.Client
	Catalog          *definition.Catalog
	DefaultWorkflow  string
	ExecutionTimeout time.Duration
}

func (jobs *TemporalJobs) Submit(ctx context.Context, job contracts.Job) (contracts.Submission, error) {
	if jobs.Catalog != nil {
		return jobs.submitConfigured(ctx, job)
	}
	if job.Task == "" {
		job.Task = job.MessageText
	}
	job, err := contracts.PrepareJob(job)
	if err != nil {
		return contracts.Submission{}, err
	}

	_, err = jobs.Client.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID:                                       job.ID,
		TaskQueue:                                contracts.OrchestratorQueue,
		WorkflowIDReusePolicy:                    enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE,
		WorkflowExecutionErrorWhenAlreadyStarted: true,
		WorkflowExecutionTimeout:                 3 * time.Hour,
	}, contracts.WorkflowName, job)

	var duplicate *serviceerror.WorkflowExecutionAlreadyStarted
	if err != nil && !errors.As(err, &duplicate) {
		return contracts.Submission{}, err
	}

	// First submission wins. Retrying an ID returns the original job.
	return contracts.Submission{JobID: job.ID, StatusURL: "/jobs/" + job.ID}, nil
}

func (jobs *TemporalJobs) Status(ctx context.Context, id string) (contracts.JobStatus, error) {
	status := contracts.JobStatus{ID: id}
	if !contracts.ValidJobID(id) {
		return status, fmt.Errorf("%w: invalid job ID", contracts.ErrInvalidJob)
	}

	description, err := jobs.Client.DescribeWorkflowExecution(ctx, id, "")
	if err != nil {
		return status, translateError(err)
	}
	status.State = strings.ToLower(description.WorkflowExecutionInfo.Status.String())
	configured := description.WorkflowExecutionInfo.Type != nil && description.WorkflowExecutionInfo.Type.Name == contracts.ConfiguredWorkflowName

	switch description.WorkflowExecutionInfo.Status {
	case enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING:
		if configured {
			status.ExecutionProgress = jobs.configuredProgress(ctx, id)
		} else {
			status.Progress = jobs.progress(ctx, id)
		}
	case enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED:
		if configured {
			var result contracts.ExecutionResult
			if err := jobs.Client.GetWorkflow(ctx, id, "").Get(ctx, &result); err != nil {
				return status, err
			}
			status.ExecutionResult = &result
			return status, nil
		}
		var result contracts.Result
		if err := jobs.Client.GetWorkflow(ctx, id, "").Get(ctx, &result); err != nil {
			return status, err
		}
		status.Result = &result
	default:
		status.Error = "Workflow " + status.State
		var result contracts.Result
		if err := jobs.Client.GetWorkflow(ctx, id, "").Get(ctx, &result); err != nil {
			status.Error = err.Error()
		}
	}
	return status, nil
}

func (jobs *TemporalJobs) Cancel(ctx context.Context, id string) error {
	if !contracts.ValidJobID(id) {
		return fmt.Errorf("%w: invalid job ID", contracts.ErrInvalidJob)
	}
	return translateError(jobs.Client.CancelWorkflow(ctx, id, ""))
}

func (jobs *TemporalJobs) Health(ctx context.Context) error {
	_, err := jobs.Client.CheckHealth(ctx, &client.CheckHealthRequest{})
	return err
}

func (jobs *TemporalJobs) progress(ctx context.Context, id string) *contracts.Progress {
	// A queued workflow may not have a worker available to answer queries yet.
	progress := &contracts.Progress{Stage: "queued"}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	value, err := jobs.Client.QueryWorkflow(ctx, id, "", contracts.StatusQuery)
	if err == nil {
		_ = value.Get(progress)
	}
	return progress
}

func translateError(err error) error {
	var missing *serviceerror.NotFound
	if errors.As(err, &missing) {
		return fmt.Errorf("%w: %v", contracts.ErrJobNotFound, err)
	}
	return err
}
