package githubci

import (
	"encoding/json"
	"fmt"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

// PhaseInspect names CI inspection in step phase observations.
const PhaseInspect = "inspect"

func activityPhases() []steps.Phase {
	return []steps.Phase{{Name: PhaseInspect, Activity: ActivityName, Completion: func(input, raw json.RawMessage) (steps.Completion, error) {
		if _, err := Descriptor().DecodeResult(raw); err != nil {
			return steps.Completion{}, err
		}
		var supplied Input
		var result Result
		if err := steps.Decode(input, &supplied); err != nil {
			return steps.Completion{}, err
		}
		if err := steps.Decode(raw, &result); err != nil {
			return steps.Completion{}, err
		}
		if result.Candidate != supplied.Candidate || result.Checks.CandidateCommit != supplied.Candidate.Commit || result.Checks.Status != result.Outcome {
			return steps.Completion{}, fmt.Errorf("CI result does not match inspected candidate")
		}
		if result.Outcome == OutcomeFailed {
			return steps.Completion{State: steps.CompletionFailed, Outcome: result.Outcome}, nil
		}
		return steps.Completion{State: steps.CompletionCompleted, Outcome: result.Outcome}, nil
	}}}
}
