package jobs

import (
	"context"
	"log/slog"
	"time"

	"github.com/ember-workbench/briquettes/internal/logging"
)

const (
	// RetryInterval is the initial delay for rescheduling pending operations.
	RetryInterval = time.Second
	// DispatchLane serializes expert sends with work-item cancellation.
	DispatchLane = "dispatch"
)

// Context starts a job logging scope for a single work item.
func Context(ctx context.Context, id string) context.Context {
	return logging.NewContext(ctx, slog.String(logging.WorkItemID, id))
}

// Backoff doubles the initial delay with elapsed time up to limit.
func Backoff(elapsed, limit time.Duration) time.Duration {
	delay := RetryInterval
	for delay <= elapsed && delay < limit {
		delay *= 2
	}
	return min(delay, limit)
}

// Locker serializes provider calls by work item and lane. On success the caller
// must release the lock after the call settles.
type Locker interface {
	TryLock(context.Context, string, string) (func(), error)
}
