package worker

import (
	"context"
	"log/slog"
	"time"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"

	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
)

// InvalidInvocationErrorType classifies nonretryable activity identity validation failures.
const InvalidInvocationErrorType = "InvalidWorkerInvocation"

type invocationInput interface {
	GetInvocation() stepcontract.Invocation
}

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
		if inv.WorkerID != descriptor.ID || inv.WorkerRevision != descriptor.Revision || !stepcontract.ValidID(inv.ExecutionID) || !stepcontract.ValidID(inv.StepID) || inv.Visit < 1 || inv.Visit > definition.MaxStepVisits || inv.WorkflowDigest == "" {
			var zero O
			return zero, temporal.NewNonRetryableApplicationError("worker identity, revision or invocation mismatch", InvalidInvocationErrorType, nil)
		}
		ctx = logging.NewContext(ctx,
			slog.String(logging.ExecutionID, inv.ExecutionID), slog.String(logging.StepID, inv.StepID),
			slog.Int(logging.Visit, inv.Visit), slog.String(logging.WorkerID, inv.WorkerID),
			slog.String(logging.WorkerRevision, inv.WorkerRevision), slog.String(logging.WorkflowDigest, inv.WorkflowDigest))
		if activity.IsActivity(ctx) {
			info := activity.GetInfo(ctx)
			logging.Enrich(ctx, slog.String(logging.ActivityID, info.ActivityID), slog.String(logging.ActivityType, info.ActivityType.Name),
				slog.String(logging.TemporalRunID, info.WorkflowExecution.RunID), slog.Int(logging.Attempt, int(info.Attempt)),
				slog.String(logging.TemporalExecutionID, events.TemporalExecutionID(info.WorkflowNamespace, inv.ExecutionID, info.WorkflowExecution.RunID)),
				slog.String(logging.AttemptID, events.AttemptID(info.WorkflowNamespace, inv.ExecutionID, info.WorkflowExecution.RunID, info.ActivityID, int(info.Attempt))))
		}

		if lifecycle != nil && lifecycle.initialize != nil {
			if err := lifecycle.initialize(ctx); err != nil {
				var zero O
				return zero, err
			}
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
