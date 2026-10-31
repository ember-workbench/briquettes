package codevisit

import (
	"encoding/json"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// CandidateType is the exact source identity shared with publication consumers.
var CandidateType = steps.JSONType[CandidateRef](CandidateTypeName, ValidateCandidate)

const FieldSourceWorkspace = "source_workspace"

// PrepareDescriptor exposes repository preparation as one configurable step.
func PrepareDescriptor() steps.Descriptor {
	return steps.Descriptor{
		Type: TypePrepare, Phases: steps.ActivityPhases(CheckoutActivity, PrepareDescriptor),
		Contract: steps.Contract{
			RequiresWorkspace: true, Outcomes: []string{OutcomeCompleted},
			Inputs: map[string]steps.Field{
				"repository":         {Type: steps.String, Optional: true},
				"base_branch":        {Type: steps.String, Optional: true},
				"working_branch":     {Type: steps.String, Optional: true},
				"candidate":          {Type: CandidateType, Optional: true},
				FieldSourceWorkspace: {Type: steps.String, Optional: true},
			},
			Outputs: map[string]steps.ValueType{"candidate": CandidateType, "workspace": workspace.ValueType},
		},
		Input: func(inv steps.Invocation, fields map[string]json.RawMessage) (any, error) {
			input, err := decodeFields[CheckoutInput](fields)
			if err != nil {
				return nil, err
			}
			input.Invocation = inv
			if err := validateCheckoutInput(input); err != nil {
				return nil, err
			}
			return input, nil
		},
	}
}

func decodeFields[T any](fields map[string]json.RawMessage) (T, error) {
	var result T
	data, err := json.Marshal(fields)
	if err == nil {
		err = steps.Decode(data, &result)
	}
	return result, err
}
