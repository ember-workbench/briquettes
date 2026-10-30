package implement

import (
	"encoding/json"
	"fmt"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/pkg/git"
	"github.com/ember-workbench/briquettes/pkg/github"
)

// ResultContract selects the implementation contract for agent.run.
const ResultContract = "implementation"

// Descriptor declares the implementation input/output contract and activity completion metadata.
func Descriptor() steps.Descriptor {
	inputs := map[string]steps.Field{
		FieldResultContract:  {Type: steps.String},
		FieldTaskTitle:       {Type: TaskTitleType},
		FieldTaskDescription: {Type: steps.String, Optional: true},
		FieldInstructions:    {Type: steps.String, Optional: true},
		FieldIssueURL:        {Type: IssueURLType, Optional: true},
	}
	outputs := map[string]steps.ValueType{FieldSummary: SummaryType}
	inputs["repository"] = steps.Field{Type: steps.String}
	inputs["base_branch"] = steps.Field{Type: steps.String}
	inputs["working_branch"] = steps.Field{Type: steps.String}
	inputs["candidate"] = steps.Field{Type: candidateType, Optional: true}
	inputs[FieldFeedback] = steps.Field{Type: steps.String, Optional: true}
	outputs[FieldCommitTitle] = CommitTitleType
	outputs["candidate"] = candidateType
	outputs["working_branch"] = steps.String
	return steps.Descriptor{Phases: codevisit.Phases(ActivityName), Operation: Operation, Select: map[string]string{FieldResultContract: ResultContract}, Contract: steps.Contract{Inputs: inputs, Outputs: outputs, Outcomes: []string{OutcomeCompleted}, RequiresWorkspace: true, AcceptsAgentSettings: true},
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
			if _, err := github.RepositoryName(input.Repository); err != nil {
				return nil, err
			}
			if !git.ValidBranch(input.BaseBranch) || !git.ValidBranch(input.WorkingBranch) || input.BaseBranch == input.WorkingBranch {
				return nil, fmt.Errorf("invalid implementation base or working branch")
			}
			if input.Candidate != nil && (input.Candidate.Repository != input.Repository || input.Candidate.WorkingBranch != input.WorkingBranch) {
				return nil, fmt.Errorf("candidate conflicts with repository or working branch")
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

// answerDescriptor validates the accepted agent answer before Git publication.
// The public step contract additionally requires the published candidate.
func answerDescriptor() steps.Descriptor {
	d := Descriptor()
	delete(d.Contract.Outputs, "candidate")
	delete(d.Contract.Outputs, "working_branch")
	return d
}

var candidateType = steps.JSONType[codevisit.CandidateRef](codevisit.CandidateTypeName, codevisit.ValidateCandidate)
