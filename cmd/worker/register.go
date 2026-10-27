package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/githubci"
	"github.com/ember-workbench/briquettes/internal/githubpr"
	"github.com/ember-workbench/briquettes/internal/gitops"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/logging"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
)

type invocationInput interface{ GetInvocation() execution.Invocation }

// guard enforces worker identity at the SDK boundary while retaining each
// operation's concrete input/output type. It does not implement business work.
func guard[I invocationInput, O any](descriptor definition.WorkerDescriptor, lifecycle *activityLifecycle, call func(context.Context, I) (O, error)) func(context.Context, I) (O, error) {
	return func(ctx context.Context, input I) (O, error) {
		if lifecycle != nil {
			owned, done, err := lifecycle.begin(ctx)
			if err != nil {
				var zero O
				return zero, err
			}
			defer done()
			ctx = owned
		}
		inv := input.GetInvocation()
		if inv.WorkerID != descriptor.ID || inv.WorkerRevision != descriptor.Revision || !execution.ValidID(inv.RunID) || !execution.ValidID(inv.StepID) || inv.Visit < 1 || inv.Visit > definition.MaxStepVisits || inv.WorkflowDigest == "" {
			var zero O
			return zero, temporal.NewNonRetryableApplicationError("worker identity, revision or invocation mismatch", "InvalidWorkerInvocation", nil)
		}
		ctx = logging.NewContext(ctx,
			slog.String(logging.RunID, inv.RunID), slog.String(logging.StepID, inv.StepID),
			slog.Int(logging.Visit, inv.Visit), slog.String(logging.WorkerID, inv.WorkerID),
			slog.String(logging.WorkerRevision, inv.WorkerRevision), slog.String(logging.WorkflowDigest, inv.WorkflowDigest))
		if activity.IsActivity(ctx) {
			info := activity.GetInfo(ctx)
			logging.Enrich(ctx, slog.String(logging.ActivityID, info.ActivityID), slog.String(logging.ActivityType, info.ActivityType.Name),
				slog.String(logging.SchedulerRunID, info.WorkflowExecution.RunID), slog.Int(logging.Attempt, int(info.Attempt)),
				slog.String(logging.ExecutionID, history.ExecutionID(info.WorkflowNamespace, inv.RunID, info.WorkflowExecution.RunID)),
				slog.String(logging.AttemptID, history.AttemptID(info.WorkflowNamespace, inv.RunID, info.WorkflowExecution.RunID, info.ActivityID, int(info.Attempt))))
		}
		started := time.Now()
		slog.InfoContext(ctx, "activity started")
		result, err := call(ctx, input)
		if err != nil {
			slog.ErrorContext(ctx, "activity failed", "error", err, logging.DurationMS, time.Since(started).Milliseconds())
		} else {
			slog.InfoContext(ctx, "activity completed", logging.DurationMS, time.Since(started).Milliseconds())
		}
		return result, err
	}
}

// registerActivities exposes only advertised capabilities under stable wire names.
func registerActivities(executor worker.Worker, c configuration) error {
	for _, operation := range c.Descriptor.Operations {
		switch operation {
		case githubpr.Operation:
			executor.RegisterActivityWithOptions(guard(c.Descriptor, c.activities, c.PR.Create), activity.RegisterOptions{Name: githubpr.ActivityName})
		case githubci.Operation:
			executor.RegisterActivityWithOptions(guard(c.Descriptor, c.activities, c.GitHub.Inspect), activity.RegisterOptions{Name: githubci.ActivityName})
		case agent.Operation:
			executor.RegisterActivityWithOptions(guard(c.Descriptor, c.activities, c.Git.Checkout), activity.RegisterOptions{Name: gitops.CheckoutActivity})
			executor.RegisterActivityWithOptions(guard(c.Descriptor, c.activities, c.Git.Commit), activity.RegisterOptions{Name: gitops.CommitWorkspaceActivity})
			executor.RegisterActivityWithOptions(guard(c.Descriptor, c.activities, c.Git.Push), activity.RegisterOptions{Name: gitops.PushCandidateActivity})
			executor.RegisterActivityWithOptions(guard(c.Descriptor, c.activities, c.Agent.Implement), activity.RegisterOptions{Name: agent.ImplementActivity})
			executor.RegisterActivityWithOptions(guard(c.Descriptor, c.activities, c.Agent.Review), activity.RegisterOptions{Name: agent.AgentReviewActivity})
			executor.RegisterActivityWithOptions(guard(c.Descriptor, c.activities, c.Agent.Report), activity.RegisterOptions{Name: agent.ReportActivity})
		default:
			return fmt.Errorf("unsupported activity operation %s", operation)
		}
	}
	return nil
}
