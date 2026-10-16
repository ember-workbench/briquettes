package orchestration

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"example.com/software-factory/internal/factory"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
)

// Jobs exposes factory operations backed by Temporal. HTTP and A2A share this service.
type Jobs struct {
	Client client.Client
}

func (jobs *Jobs) Submit(ctx context.Context, job factory.Job) (factory.Submission, error) {
	job, err := factory.PrepareJob(job)
	if err != nil {
		return factory.Submission{}, err
	}

	_, err = jobs.Client.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID:                                       job.ID,
		TaskQueue:                                OrchestratorQueue,
		WorkflowIDReusePolicy:                    enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE,
		WorkflowExecutionErrorWhenAlreadyStarted: true,
		WorkflowExecutionTimeout:                 3 * time.Hour,
	}, Workflow, job)

	var duplicate *serviceerror.WorkflowExecutionAlreadyStarted
	if err != nil && !errors.As(err, &duplicate) {
		return factory.Submission{}, err
	}

	// First submission wins. Retrying an ID returns the original job.
	return factory.Submission{JobID: job.ID, StatusURL: "/jobs/" + job.ID}, nil
}

func (jobs *Jobs) Status(ctx context.Context, id string) (factory.JobStatus, error) {
	status := factory.JobStatus{ID: id}
	if !factory.ValidJobID(id) {
		return status, fmt.Errorf("%w: invalid job ID", factory.ErrInvalidJob)
	}

	description, err := jobs.Client.DescribeWorkflowExecution(ctx, id, "")
	if err != nil {
		return status, translateError(err)
	}
	status.State = strings.ToLower(description.WorkflowExecutionInfo.Status.String())

	switch description.WorkflowExecutionInfo.Status {
	case enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING:
		status.Progress = jobs.progress(ctx, id)
	case enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED:
		var result factory.Result
		if err := jobs.Client.GetWorkflow(ctx, id, "").Get(ctx, &result); err != nil {
			return status, err
		}
		status.Result = &result
	default:
		status.Error = "Workflow " + status.State
		var result factory.Result
		if err := jobs.Client.GetWorkflow(ctx, id, "").Get(ctx, &result); err != nil {
			status.Error = err.Error()
		}
	}
	return status, nil
}

func (jobs *Jobs) Cancel(ctx context.Context, id string) error {
	if !factory.ValidJobID(id) {
		return fmt.Errorf("%w: invalid job ID", factory.ErrInvalidJob)
	}
	return translateError(jobs.Client.CancelWorkflow(ctx, id, ""))
}

func (jobs *Jobs) Health(ctx context.Context) error {
	_, err := jobs.Client.CheckHealth(ctx, &client.CheckHealthRequest{})
	return err
}

func (jobs *Jobs) progress(ctx context.Context, id string) *factory.Progress {
	// A queued workflow may not have a worker available to answer queries yet.
	progress := &factory.Progress{Stage: "queued"}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	value, err := jobs.Client.QueryWorkflow(ctx, id, "", StatusQuery)
	if err == nil {
		_ = value.Get(progress)
	}
	return progress
}

func translateError(err error) error {
	var missing *serviceerror.NotFound
	if errors.As(err, &missing) {
		return fmt.Errorf("%w: %v", factory.ErrJobNotFound, err)
	}
	return err
}
