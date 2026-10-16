// Package agent implements application work performed by Temporal activities.
// Temporal supplies delivery and retries; these activities manage repositories
// and invoke an existing coding harness to produce or review a candidate.
package agent

import (
	"context"
	"time"

	"example.com/software-factory/internal/harness"
	"go.temporal.io/sdk/activity"
)

type Activities struct {
	Harness    *harness.Briquettes
	ProjectDir string
	DataDir    string
	ReviewDir  string
}

// heartbeat tells Temporal that this worker is still executing the activity.
// Our activity policy allows 30 seconds between heartbeats, so a lost worker
// can be detected before the full activity timeout expires. Heartbeats do not
// keep the model's HTTP connection alive or extend any execution deadline.
// They also do not save or resume the harness conversation.
func heartbeat(ctx context.Context) func() {
	stop := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			activity.RecordHeartbeat(ctx, "Worker is running")
			select {
			case <-stop:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() {
		close(stop)
		<-stopped
	}
}

func clip(text string, limit int) string {
	if len(text) > limit {
		return text[:limit]
	}
	return text
}
