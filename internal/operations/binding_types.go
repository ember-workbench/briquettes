package operations

import (
	"encoding/json"

	"github.com/ember-workbench/briquettes/internal/execution"
)

// Binding supplies either a literal Value or a reference From the execution state.
// Default is a fallback for an unavailable reference, not for an empty value.
type Binding struct {
	From    string          `json:"from,omitempty"`
	Value   json.RawMessage `json:"value,omitempty"`
	Default json.RawMessage `json:"default,omitempty"`
}

// BindingState contains values visible to the interpreter. Incoming follows the
// most recent edge; Outputs keeps the latest completed visit for each named step.
type BindingState struct {
	Workflow string
	Inputs   map[string]string
	Incoming execution.StepResult
	Outputs  map[string]execution.StepResult
}
