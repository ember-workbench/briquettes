// Package temporal adapts execution commands and observations to Temporal.
package temporal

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
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/orchestrator"
)

const executionStatusTimeout = 3 * time.Second
const progressQueryTimeout = 3 * time.Second
const executionPlanMemoKey = "plan_id"

// Engine owns Temporal client operations for application executions.
type Engine struct {
	Client    client.Client
	namespace string
}

// New wraps the composition root's Temporal client.
func New(c client.Client, namespace string) *Engine { return &Engine{Client: c, namespace: namespace} }

// Start starts a saved execution or verifies its previous start belongs to the same plan.
func (executions *Engine) Start(ctx context.Context, saved executionmodel.SavedExecution) error {
	_, err := executions.Client.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: saved.Snapshot.ExecutionID, TaskQueue: orchestrator.TaskQueue, WorkflowIDReusePolicy: enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE, WorkflowExecutionErrorWhenAlreadyStarted: true, WorkflowExecutionTimeout: saved.Timeout, Memo: map[string]any{executionPlanMemoKey: saved.Plan.ID}}, orchestrator.WorkflowName, saved.Snapshot)
	var duplicate *serviceerror.WorkflowExecutionAlreadyStarted
	if errors.As(err, &duplicate) {
		description, observeErr := executions.Client.DescribeWorkflowExecution(ctx, saved.Snapshot.ExecutionID, "")
		if observeErr != nil {
			return translateError(observeErr)
		}
		if !executionMatchesPlan(description.GetWorkflowExecutionInfo(), saved.Plan.ID) {
			return fmt.Errorf("%w: choose a new execution ID", executionmodel.ErrExecutionConflict)
		}
	}
	if err != nil && !errors.As(err, &duplicate) {
		return translateError(err)
	}
	return nil
}

// Observe reads live execution state and any completed result.
func (executions *Engine) Observe(ctx context.Context, id, planID string) (executionmodel.Execution, error) {
	status := executionmodel.Execution{ID: id}
	ctx, cancel := context.WithTimeout(ctx, executionStatusTimeout)
	defer cancel()
	description, err := executions.Client.DescribeWorkflowExecution(ctx, id, "")
	if err != nil {
		if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
			return status, ctx.Err()
		}
		return status, translateError(err)
	}
	if planID != "" && !executionMatchesPlan(description.GetWorkflowExecutionInfo(), planID) {
		return status, executionmodel.ErrExecutionConflict
	}
	if runID := description.GetWorkflowExecutionInfo().GetExecution().GetRunId(); runID != "" {
		status.ObservationScope = events.TemporalExecutionID(executions.namespace, id, runID)
	}
	switch description.WorkflowExecutionInfo.Status {
	case enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING, enumspb.WORKFLOW_EXECUTION_STATUS_CONTINUED_AS_NEW:
		status.State = events.StateRunning
		status.ExecutionProgress = executions.progress(ctx, id)
	case enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED:
		status.State = events.StateCompleted
		var result executionmodel.Result
		if err := executions.Client.GetWorkflow(ctx, id, "").Get(ctx, &result); err != nil {
			slog.WarnContext(ctx, "execution result unavailable", "error", err)
		} else {
			status.ExecutionResult = &result
		}
	case enumspb.WORKFLOW_EXECUTION_STATUS_FAILED:
		status.State = events.StateFailed
	case enumspb.WORKFLOW_EXECUTION_STATUS_CANCELED:
		status.State = events.StateCanceled
	case enumspb.WORKFLOW_EXECUTION_STATUS_TIMED_OUT:
		status.State = events.StateTimedOut
	case enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED:
		status.State = events.StateTerminated
	default:
		status.State = events.StateUnknown
	}
	if info := description.WorkflowExecutionInfo; info != nil {
		if info.StartTime != nil {
			value := info.StartTime.AsTime()
			status.StartedAt = &value
		}
		if info.CloseTime != nil {
			value := info.CloseTime.AsTime()
			status.ClosedAt = &value
		}
	}
	switch status.State {
	case events.StateFailed, events.StateCanceled, events.StateTimedOut, events.StateTerminated:
		status.Error = "Execution " + status.State
	}
	return status, nil
}

func (executions *Engine) progress(ctx context.Context, id string) *executionmodel.Progress {
	progress := &executionmodel.Progress{Stage: executionmodel.ProgressStageQueued}
	ctx, cancel := context.WithTimeout(ctx, progressQueryTimeout)
	defer cancel()
	value, err := executions.Client.QueryWorkflow(ctx, id, "", orchestrator.StatusQuery)
	if err == nil {
		_ = value.Get(progress)
	}
	return progress
}
func executionMatchesPlan(info *workflowpb.WorkflowExecutionInfo, expected string) bool {
	var actual string
	payload := info.GetMemo().GetFields()[executionPlanMemoKey]
	return payload != nil && converter.GetDefaultDataConverter().FromPayload(payload, &actual) == nil && actual == expected
}

// Cancel requests cancellation after checking retained application ownership.
func (executions *Engine) Cancel(ctx context.Context, id, planID string) error {
	if planID != "" {
		description, err := executions.Client.DescribeWorkflowExecution(ctx, id, "")
		if err != nil {
			return translateError(err)
		}
		if !executionMatchesPlan(description.GetWorkflowExecutionInfo(), planID) {
			return executionmodel.ErrExecutionConflict
		}
	}
	return translateError(executions.Client.CancelWorkflow(ctx, id, ""))
}

// Health checks the Temporal connection.
func (executions *Engine) Health(ctx context.Context) error {
	_, err := executions.Client.CheckHealth(ctx, &client.CheckHealthRequest{})
	return err
}
func translateError(err error) error {
	var missing *serviceerror.NotFound
	if errors.As(err, &missing) {
		return executionmodel.ErrExecutionNotFound
	}
	return err
}
