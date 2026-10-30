package report

import (
	"encoding/json"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

func activityPhases() []steps.Phase {
	return []steps.Phase{{Name: workspace.PhaseAgent, Activity: ActivityName, Completion: func(_ json.RawMessage, raw json.RawMessage) (steps.Completion, error) {
		if _, err := Descriptor().DecodeResult(raw); err != nil {
			return steps.Completion{}, err
		}
		var result Result
		if err := steps.Decode(raw, &result); err != nil {
			return steps.Completion{}, err
		}
		if err := result.Report.Validate(); err != nil {
			return steps.Completion{}, err
		}
		return steps.Completion{State: steps.CompletionCompleted, Outcome: result.Outcome}, nil
	}}}
}
