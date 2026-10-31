package orchestrator

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	"go.temporal.io/sdk/workflow"

	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
)

// executeStep fixes bindings for one visit, delegates effects to its owner and
// handles only declared polling policy. It knows no concrete step or activity.
func (o *Orchestrator) executeStep(ctx workflow.Context, step definition.Step, policy definition.StepPolicy, inv steps.Invocation, state steps.BindingState, worker definition.WorkerDescriptor, runtime *agentconfig.Runtime, localWorkspaces []string) (steps.Result, error) {
	descriptor, input, err := definition.BuildInput(step.Type, step.With, inv, state, o.registry)
	if err != nil {
		return steps.Result{}, err
	}
	executor := o.executors[descriptor.Type]
	if executor == nil {
		return steps.Result{}, fmt.Errorf("step %s has no registered executor", step.ID)
	}
	if worker.Queue == "" {
		return steps.Result{}, fmt.Errorf("worker %s has no queue", step.Worker)
	}
	if runtime != nil && !descriptor.Contract.AcceptsAgentSettings {
		return steps.Result{}, fmt.Errorf("step %s does not accept agent settings", step.ID)
	}
	timeout, err := time.ParseDuration(policy.Timeout)
	if err != nil {
		return steps.Result{}, err
	}
	schedule, err := time.ParseDuration(policy.ScheduleTimeout)
	if err != nil {
		return steps.Result{}, err
	}
	var deadline time.Time
	if step.Poll != nil {
		wait, err := time.ParseDuration(step.Poll.Timeout)
		if err != nil {
			return steps.Result{}, err
		}
		deadline = workflow.Now(ctx).Add(wait)
	}
	for poll := 1; ; poll++ {
		request := steps.ExecutionRequest{Invocation: inv, Input: input, Queue: worker.Queue, WorkspaceGroup: worker.WorkspaceGroup, Timeout: timeout, ScheduleTimeout: schedule, Attempts: policy.Attempts, Runtime: runtime, ActivityID: workspaceflow.BusinessActivityID(ctx, steps.ActivityID(inv, strconv.Itoa(poll)))}
		request.WorkspaceName = step.Workspace
		request.Conversation = step.Conversation
		request.LocalWorkspaces = slices.Clone(localWorkspaces)
		if !deadline.IsZero() {
			remaining := deadline.Sub(workflow.Now(ctx))
			if remaining <= 0 {
				return steps.Result{}, fmt.Errorf("step %s polling timeout", step.ID)
			}
			request.Timeout = min(timeout, remaining)
			request.ScheduleTimeout = min(schedule, remaining)
		}
		output, err := executor.Execute(ctx, request)
		if err != nil {
			return output, err
		}
		raw, err := steps.EncodeResult(output)
		if err != nil {
			return output, err
		}
		output, err = descriptor.DecodeResult(raw)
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
			return output, fmt.Errorf("step %s polling timeout", step.ID)
		}
		if err := workflow.Sleep(ctx, min(interval, remaining)); err != nil {
			return output, err
		}
	}
}
