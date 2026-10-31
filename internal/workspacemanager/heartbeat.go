package workspacemanager

import (
	"context"
	"time"

	"go.temporal.io/sdk/activity"
)

// HeartbeatInterval bounds cancellation delivery while a transfer is running.
const HeartbeatInterval = time.Second

// Heartbeats deliver Temporal cancellation while rsync is still running. Joining
// the sender keeps all activity-owned work finished before releasing the slot.
func heartbeat(ctx context.Context) func() {
	if !activity.IsActivity(ctx) {
		return func() {}
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(HeartbeatInterval)
		defer ticker.Stop()
		for {
			activity.RecordHeartbeat(ctx)
			select {
			case <-stop:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() { close(stop); <-done }
}
