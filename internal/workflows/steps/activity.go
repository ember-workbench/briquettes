package steps

import "encoding/json"

// ActivityPhase names the single business activity represented by a step.
const ActivityPhase = "activity"

// ActivityPhases exposes a direct activity mapping to history projection.
// It does not schedule work or expand a configured step into other activities.
func ActivityPhases(name string, descriptor func() Descriptor) []Phase {
	return []Phase{{Name: ActivityPhase, Activity: name, Completion: func(_ json.RawMessage, raw json.RawMessage) (Completion, error) {
		d := descriptor()
		result, err := d.DecodeResult(raw)
		if err != nil {
			return Completion{}, err
		}
		state := CompletionCompleted
		if d.OutcomeState != nil {
			state = d.OutcomeState(result.Outcome)
		}
		return Completion{State: state, Outcome: result.Outcome}, nil
	}}}
}
