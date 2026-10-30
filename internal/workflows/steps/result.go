package steps

import "encoding/json"

// Result is the validated operation output used for routing and bindings.
// Exports contain only the fields declared by that operation’s fixed contract.
type Result struct {
	Outcome string                     `json:"outcome"`
	Exports map[string]json.RawMessage `json:"exports"`
}

// VisitResult records one completed logical step visit and its exported result.
type VisitResult struct {
	Invocation Invocation `json:"invocation"`
	Result     Result     `json:"result"`
}

// EncodeResult flattens only the declared result envelope for contract validation.
func EncodeResult(result Result) (json.RawMessage, error) {
	fields := map[string]json.RawMessage{}
	for name, value := range result.Exports {
		fields[name] = value
	}
	fields[FieldOutcome], _ = json.Marshal(result.Outcome)
	return json.Marshal(fields)
}
