package executions

import stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"

// Result records the workflow's terminal outcome and ordered completed visits.
type Result struct {
	Outcome string                     `json:"outcome"`
	Visits  []stepcontract.VisitResult `json:"visits"`
}
