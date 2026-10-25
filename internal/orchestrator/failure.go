package orchestrator

import "github.com/ember-workbench/briquettes/internal/execution"

// VisitLimitDetails distinguishes graph exhaustion from infrastructure retry
// exhaustion and retains the final feedback that could not be addressed.
type VisitLimitDetails struct {
	StepID     string               `json:"step_id"`
	MaxVisits  int                  `json:"max_visits"`
	Outcome    string               `json:"outcome"`
	LastResult execution.StepResult `json:"last_result"`
}
