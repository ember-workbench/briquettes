package steps

import "encoding/json"

// Binding supplies either a literal Value or a reference From the execution state.
// Default is a fallback for an unavailable reference, not for an empty value.
type Binding struct {
	From    string          `json:"from,omitempty"`
	Value   json.RawMessage `json:"value,omitempty"`
	Default json.RawMessage `json:"default,omitempty"`
}
