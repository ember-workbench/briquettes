package steps

import "encoding/json"

// CompletionState describes whether an owner-validated activity result finishes its step.
// An activity that returned successfully may still report a failed business outcome.
type CompletionState string

// Completion pairs an owner-validated completion state with the step's business outcome.
type Completion struct {
	State   CompletionState
	Outcome string
}

// FinalFor requires a known outcome when configured polling can retain the visit.
func (c Completion) FinalFor(pollOutcome string) bool {
	if c.State != CompletionCompleted && c.State != CompletionFailed {
		return false
	}
	return pollOutcome == "" || (c.Outcome != "" && c.Outcome != pollOutcome)
}

const (
	// CompletionCompleted marks a phase result that completed its owning step successfully.
	CompletionCompleted CompletionState = "completed"
	// CompletionFailed marks a phase result that completed its owning step with a failed outcome.
	CompletionFailed CompletionState = "failed"
)

// Phase describes the direct activity observation for a configured step visit.
// A nil Completion means that finishing this activity cannot finish the step.
type Phase struct {
	Activity   string
	Name       string
	Completion func(input, result json.RawMessage) (Completion, error)
}
