package codevisit

import (
	"encoding/json"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// PushDescriptor exposes explicit publication for an exact committed candidate.
func PushDescriptor() steps.Descriptor {
	return steps.Descriptor{Type: TypePush, Phases: steps.ActivityPhases(PushCandidateActivity, PushDescriptor),
		Contract: steps.Contract{RequiresWorkspace: true, Outcomes: []string{OutcomeCompleted},
			Inputs:  map[string]steps.Field{"candidate": {Type: CandidateType}},
			Outputs: map[string]steps.ValueType{"candidate": CandidateType, "workspace": workspace.ValueType},
		}, Input: func(inv steps.Invocation, fields map[string]json.RawMessage) (any, error) {
			input, err := decodeFields[PushInput](fields)
			input.Invocation = inv
			return input, err
		}}
}
