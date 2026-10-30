package review

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubci"
)

// ResultContract selects the review contract for agent.run.
const ResultContract = "review"

// Descriptor declares the review input/output contract and activity completion metadata.
func Descriptor() steps.Descriptor {
	inputs := map[string]steps.Field{
		FieldResultContract:  {Type: steps.String},
		FieldTaskTitle:       {Type: TaskTitleType},
		FieldTaskDescription: {Type: steps.String, Optional: true},
		FieldInstructions:    {Type: steps.String, Optional: true},
		FieldIssueURL:        {Type: IssueURLType, Optional: true},
	}
	outputs := map[string]steps.ValueType{FieldSummary: SummaryType}
	inputs["candidate"] = steps.Field{Type: candidateType}
	inputs["checks"] = steps.Field{Type: githubci.CheckReportType, Optional: true}
	outputs[FieldFeedback] = steps.String
	outputs[FieldCommitTitle] = CommitTitleType
	outputs["candidate"] = candidateType
	outputs["working_branch"] = steps.String
	return steps.Descriptor{Phases: codevisit.Phases(ActivityName), Operation: Operation, Select: map[string]string{FieldResultContract: ResultContract}, Contract: steps.Contract{Inputs: inputs, Outputs: outputs, Outcomes: []string{OutcomeApproved, OutcomeChangesRequested}, RequiresWorkspace: true, AcceptsAgentSettings: true},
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
			if input.Candidate == nil {
				return nil, fmt.Errorf("review requires a candidate")
			}
			if input.Checks != nil && (input.Checks.CandidateCommit != input.Candidate.Commit || input.Checks.Status != githubci.OutcomePassed) {
				return nil, fmt.Errorf("CI result must pass for the reviewed commit")
			}
			return input, nil
		},
		ValidateResult: func(result steps.Result) error {
			if result.Outcome == OutcomeChangesRequested {
				var feedback string
				_ = json.Unmarshal(result.Exports[FieldFeedback], &feedback)
				if strings.TrimSpace(feedback) == "" {
					return fmt.Errorf("rejection needs actionable feedback")
				}
			}
			return nil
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
