package report

import (
	"encoding/json"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

// ResultContract selects the report publication contract for agent.run.
const ResultContract = "report"

// Descriptor declares the report publication input/output contract and activity completion metadata.
func Descriptor() steps.Descriptor {
	inputs := map[string]steps.Field{
		FieldResultContract:  {Type: steps.String},
		FieldTaskTitle:       {Type: TaskTitleType},
		FieldTaskDescription: {Type: steps.String, Optional: true},
		FieldInstructions:    {Type: steps.String, Optional: true},
		FieldIssueURL:        {Type: IssueURLType, Optional: true},
	}
	outputs := map[string]steps.ValueType{FieldSummary: SummaryType}
	inputs[FieldFeedback] = steps.Field{Type: steps.String, Optional: true}
	outputs["report"] = steps.JSONType[artifact.Ref]("artifact", artifact.Ref.Validate)
	return steps.Descriptor{Phases: activityPhases(), Operation: Operation, Select: map[string]string{FieldResultContract: ResultContract}, Contract: steps.Contract{Inputs: inputs, Outputs: outputs, Outcomes: []string{OutcomeCompleted}, RequiresWorkspace: true, AcceptsAgentSettings: true},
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
