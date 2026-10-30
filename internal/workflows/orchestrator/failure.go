package orchestrator

import stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"

// VisitLimitDetails distinguishes graph exhaustion from infrastructure retry
// exhaustion and retains the final feedback that could not be addressed.
type VisitLimitDetails struct {
	StepID     string              `json:"step_id"`
	MaxVisits  int                 `json:"max_visits"`
	Outcome    string              `json:"outcome"`
	LastResult stepcontract.Result `json:"last_result"`
}
