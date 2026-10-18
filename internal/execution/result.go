package execution

import "encoding/json"

// StepResult is the validated operation output used for routing and bindings.
// Exports contain only the fields declared by that operation’s fixed contract.
type StepResult struct {
	Outcome string                     `json:"outcome"`
	Exports map[string]json.RawMessage `json:"exports"`
}

// VisitResult records one completed logical step visit and its exported result.
type VisitResult struct {
	Invocation Invocation `json:"invocation"`
	Result     StepResult `json:"result"`
}

// Result records the terminal business outcome and completed step visits.
// Activity attempts and pending polls are recorded in Temporal history instead.
type Result struct {
	Outcome string        `json:"outcome"`
	History []VisitResult `json:"history"`
}

// StepResultLimit bounds the encoded public operation response.
const StepResultLimit = 64 * 1024
