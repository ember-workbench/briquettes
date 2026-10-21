package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/repositoryworkflow"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
)

// WorkflowLoader reads the named workflow from a repository branch.
type WorkflowLoader interface {
	Load(context.Context, string, string, string) (repositoryworkflow.Loaded, error)
}

// TemporalJobs exposes factory operations backed by Temporal. HTTP and A2A share this service.
type TemporalJobs struct {
	Client           client.Client
	Loader           WorkflowLoader
	Workers          map[string]definition.WorkerDescriptor
	ExecutionTimeout time.Duration
}

// Status reads execution state and any completed result from Temporal.
func (jobs *TemporalJobs) Status(ctx context.Context, id string) (Status, error) {
	ctx = jobLogContext(ctx, id)
	status := Status{ID: id}
	if !execution.ValidID(id) {
		return status, fmt.Errorf("%w: invalid job ID", ErrInvalidJob)
	}

	description, err := jobs.Client.DescribeWorkflowExecution(ctx, id, "")
	if err != nil {
		return status, translateError(err)
	}
	status.State = strings.ToLower(description.WorkflowExecutionInfo.Status.String())
	switch description.WorkflowExecutionInfo.Status {
	case enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING:
		status.ExecutionProgress = jobs.progress(ctx, id)
	case enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED:
		var result execution.Result
		if err := jobs.Client.GetWorkflow(ctx, id, "").Get(ctx, &result); err != nil {
			return status, err
		}
		status.ExecutionResult = &result
	default:
		status.Error = "Workflow " + status.State
		var result execution.Result
		if err := jobs.Client.GetWorkflow(ctx, id, "").Get(ctx, &result); err != nil {
			status.Error = err.Error()
		}
	}

	return status, nil
}

// Cancel requests cooperative cancellation of the identified execution.
func (jobs *TemporalJobs) Cancel(ctx context.Context, id string) error {
	ctx = jobLogContext(ctx, id)
	if !execution.ValidID(id) {
		return fmt.Errorf("%w: invalid job ID", ErrInvalidJob)
	}
	return translateError(jobs.Client.CancelWorkflow(ctx, id, ""))
}

// Health checks the Temporal connection used by job operations.
func (jobs *TemporalJobs) Health(ctx context.Context) error {
	_, err := jobs.Client.CheckHealth(ctx, &client.CheckHealthRequest{})
	return err
}

func translateError(err error) error {
	var missing *serviceerror.NotFound
	if errors.As(err, &missing) {
		return fmt.Errorf("%w: %v", ErrJobNotFound, err)
	}
	return err
}

func jobLogContext(ctx context.Context, id string) context.Context {
	if execution.ValidID(id) {
		return logging.Enrich(ctx, slog.String(logging.JobID, id))
	}
	return ctx
}
