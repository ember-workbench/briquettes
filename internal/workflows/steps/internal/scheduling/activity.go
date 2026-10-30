// Package scheduling supplies the common scheduling mechanics of step executors.
package scheduling

import (
	"encoding/json"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

// Options translates resolved step policy into activity timeouts and cancellation behavior.
func Options(r steps.ExecutionRequest, id string, heartbeat time.Duration) workflow.ActivityOptions {
	return workflow.ActivityOptions{ActivityID: id, TaskQueue: r.Queue, StartToCloseTimeout: r.Timeout, ScheduleToCloseTimeout: r.ScheduleTimeout, HeartbeatTimeout: heartbeat, WaitForCancellation: true, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: int32(r.Attempts)}}
}

// Execute schedules one typed activity and validates its result through the descriptor.
func Execute(ctx workflow.Context, r steps.ExecutionRequest, name string, input any, d steps.Descriptor, heartbeat time.Duration) (steps.Result, error) {
	var raw json.RawMessage
	call := workflow.WithActivityOptions(ctx, Options(r, r.ActivityID, heartbeat))
	if err := workflow.ExecuteActivity(call, name, input).Get(ctx, &raw); err != nil {
		return steps.Result{}, err
	}
	return d.DecodeResult(raw)
}
