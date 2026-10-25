package orchestrator

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/agentconfig"
	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/operations"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

// executeStep keeps resolved inputs fixed across retries and polls. Temporal owns
// activity retries; this loop creates new inspection activities after pending
// outcomes and waits with workflow timers, within one visit’s polling deadline.
func executeStep(ctx workflow.Context, step definition.Step, policy definition.StepPolicy, inv execution.Invocation, state operations.BindingState, w definition.WorkerDescriptor, runtime *agentconfig.Runtime) (execution.StepResult, error) {
	operation, input, err := operations.BuildInput(step.Operation, step.With, inv, state)
	if err != nil {
		return execution.StepResult{}, err
	}
	if runtime != nil {
		switch v := input.(type) {
		case agent.ImplementationInput:
			v.Runtime = runtime
			input = v
		case agent.AgentReviewInput:
			v.Runtime = runtime
			input = v
		case agent.ReportInput:
			v.Runtime = runtime
			input = v
		default:
			return execution.StepResult{}, fmt.Errorf("agent settings on non-agent activity")
		}
	}
	if w.Queue == "" {
		return execution.StepResult{}, fmt.Errorf("worker %s has no queue", step.Worker)
	}
	timeout, err := time.ParseDuration(policy.Timeout)
	if err != nil {
		return execution.StepResult{}, err
	}
	schedule, err := time.ParseDuration(policy.ScheduleTimeout)
	if err != nil {
		return execution.StepResult{}, err
	}
	var deadline time.Time
	if step.Poll != nil {
		wait, err := time.ParseDuration(step.Poll.Timeout)
		if err != nil {
			return execution.StepResult{}, err
		}
		deadline = workflow.Now(ctx).Add(wait)
	}
	for poll := 1; ; poll++ {
		// The poll number distinguishes scheduled inspections. Temporal attempts
		// reuse an ActivityID, while invocation receipts are keyed by step/visit.
		options := workflow.ActivityOptions{ActivityID: fmt.Sprintf("%s/%d/%d", step.ID, inv.Visit, poll), TaskQueue: w.Queue, StartToCloseTimeout: timeout, ScheduleToCloseTimeout: schedule, WaitForCancellation: true, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: int32(policy.Attempts)}}
		if step.Operation == agent.Operation {
			options.HeartbeatTimeout = agentHeartbeatTimeout
		}
		if !deadline.IsZero() {
			remaining := deadline.Sub(workflow.Now(ctx))
			if remaining <= 0 {
				return execution.StepResult{}, fmt.Errorf("CI-wait timeout")
			}
			options.StartToCloseTimeout = min(timeout, remaining)
			options.ScheduleToCloseTimeout = min(schedule, remaining)
		}
		if operation.Execution == operations.ExecutionCodeVisit {
			return executeCodeVisit(ctx, step, operation, options, inv, input, w.WorkspaceOwner)
		}
		callCtx := workflow.WithActivityOptions(ctx, options)
		var raw json.RawMessage
		if err := workflow.ExecuteActivity(callCtx, operation.Activity, input).Get(ctx, &raw); err != nil {
			return execution.StepResult{}, err
		}
		output, err := operations.DecodeActivityResult(operation, raw)
		if err != nil {
			return output, err
		}
		if step.Poll == nil || output.Outcome != step.Poll.Outcome {
			return output, nil
		}
		interval, err := time.ParseDuration(step.Poll.Interval)
		if err != nil || interval <= 0 {
			return output, fmt.Errorf("invalid poll interval")
		}
		remaining := deadline.Sub(workflow.Now(ctx))
		if remaining <= 0 {
			return output, fmt.Errorf("CI-wait timeout")
		}
		if err := workflow.Sleep(ctx, min(interval, remaining)); err != nil {
			return output, err
		}
	}
}
