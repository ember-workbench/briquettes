package executions

import (
	"github.com/ember-workbench/briquettes/internal/events"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

// Detail combines an application execution with its Temporal, visit, attempt and session observations.
type Detail struct {
	// VisitOrder combines recorded workflow occurrence times and capture occurrence times.
	VisitOrder         []string                       `json:"-"`
	PendingOperations  map[string]*[]PendingOperation `json:"-"`
	Execution          executionmodel.Execution       `json:"execution"`
	TemporalExecutions []events.TemporalExecution     `json:"temporal_executions"`
	Visits             []executionmodel.Visit         `json:"visits"`
	Attempts           []executionmodel.Attempt       `json:"attempts"`
	Sessions           []events.Session               `json:"sessions"`
	Processing         events.ProcessingSummary       `json:"processing"`
}
