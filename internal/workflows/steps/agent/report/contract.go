package report

import (
	"encoding/json"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// Descriptor declares the report publication input/output contract and activity completion metadata.
func Descriptor() steps.Descriptor {
	inputs := map[string]steps.Field{
		FieldTaskTitle:       {Type: TaskTitleType},
		FieldTaskDescription: {Type: steps.String, Optional: true},
		FieldInstructions:    {Type: steps.String, Optional: true},
		FieldIssueURL:        {Type: IssueURLType, Optional: true},
	}
	outputs := map[string]steps.ValueType{FieldSummary: SummaryType, "workspace": workspace.ValueType}
	inputs[FieldFeedback] = steps.Field{Type: steps.String, Optional: true}
	outputs["report"] = steps.JSONType[artifact.Ref]("artifact", artifact.Ref.Validate)
	return steps.Descriptor{Phases: steps.ActivityPhases(ActivityName, Descriptor), Type: Type, Contract: steps.Contract{Inputs: inputs, Outputs: outputs, Outcomes: []string{OutcomeCompleted}, RequiresWorkspace: true, AcceptsAgentSettings: true},
		Input: func(inv steps.Invocation, fields map[string]json.RawMessage) (any, error) {
			encoded, err := json.Marshal(fields)
			if err != nil {
				return nil, err
			}
			var input Input
			if err := steps.Decode(encoded, &input); err != nil {
				return nil, err
			}
			input.Invocation = inv
			if err := ValidateTaskTitle(input.TaskTitle); err != nil {
				return nil, err
			}
			return input, nil
		},
		ApplyInstructions: func(bindings map[string]steps.Binding, text string) error {
			data, err := json.Marshal(text)
			if err != nil {
				return err
			}
			bindings[FieldInstructions] = steps.Binding{Value: data}
			return nil
		},
	}
}
