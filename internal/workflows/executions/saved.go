package executions

import (
	"time"

	"github.com/ember-workbench/briquettes/internal/workflows/plans"
)

// SavedExecution retains submission facts, independent of collected Temporal state.
type SavedExecution struct {
	Plan      plans.Plan
	Snapshot  Snapshot
	Timeout   time.Duration
	Confirmed bool
}
