package main

import (
	"context"
	"fmt"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/githubci"
	"github.com/ember-workbench/briquettes/internal/githubpr"
	"github.com/ember-workbench/briquettes/internal/gitops"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
)

type invocationInput interface{ GetInvocation() execution.Invocation }

// guard enforces worker identity at the SDK boundary while retaining each
// operation's concrete input/output type. It does not implement business work.
func guard[I invocationInput, O any](descriptor definition.WorkerDescriptor, call func(context.Context, I) (O, error)) func(context.Context, I) (O, error) {
	return func(ctx context.Context, input I) (O, error) {
		inv := input.GetInvocation()
		if inv.WorkerID != descriptor.ID || inv.WorkerRevision != descriptor.Revision || !execution.ValidID(inv.JobID) || !execution.ValidID(inv.StepID) || inv.Visit < 1 || inv.Visit > definition.MaxStepVisits || inv.WorkflowDigest == "" {
			var zero O
			return zero, temporal.NewNonRetryableApplicationError("worker identity, revision or invocation mismatch", "InvalidWorkerInvocation", nil)
		}
		return call(ctx, input)
	}
}

// registerActivities exposes only advertised capabilities under stable wire names.
func registerActivities(executor worker.Worker, c configuration) error {
	for _, operation := range c.Descriptor.Operations {
		switch operation {
		case githubpr.Operation:
			executor.RegisterActivityWithOptions(guard(c.Descriptor, c.PR.Create), activity.RegisterOptions{Name: githubpr.ActivityName})
		case githubci.Operation:
			executor.RegisterActivityWithOptions(guard(c.Descriptor, c.GitHub.Inspect), activity.RegisterOptions{Name: githubci.ActivityName})
		case agent.Operation:
			executor.RegisterActivityWithOptions(guard(c.Descriptor, c.Git.Checkout), activity.RegisterOptions{Name: gitops.CheckoutActivity})
			executor.RegisterActivityWithOptions(guard(c.Descriptor, c.Git.Commit), activity.RegisterOptions{Name: gitops.CommitWorkspaceActivity})
			executor.RegisterActivityWithOptions(guard(c.Descriptor, c.Git.Push), activity.RegisterOptions{Name: gitops.PushCandidateActivity})
			executor.RegisterActivityWithOptions(guard(c.Descriptor, c.Agent.Implement), activity.RegisterOptions{Name: agent.ImplementActivity})
			executor.RegisterActivityWithOptions(guard(c.Descriptor, c.Agent.Review), activity.RegisterOptions{Name: agent.AgentReviewActivity})
			executor.RegisterActivityWithOptions(guard(c.Descriptor, c.Agent.Report), activity.RegisterOptions{Name: agent.ReportActivity})
		default:
			return fmt.Errorf("unsupported activity operation %s", operation)
		}
	}
	return nil
}
