package definition

import (
	"time"

	"github.com/ember-workbench/briquettes/internal/execution"
)

// SavedRun retains submission facts, independent of collected execution state.
type SavedRun struct {
	Plan      execution.Plan
	Snapshot  Execution
	Timeout   time.Duration
	Confirmed bool
}
