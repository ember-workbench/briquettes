package review

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubci"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// Descriptor declares the review input/output contract and activity completion metadata.
func Descriptor() steps.Descriptor {
	inputs := map[string]steps.Field{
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
	outputs["workspace"] = workspace.ValueType

	return steps.Descriptor{Phases: steps.ActivityPhases(ActivityName, Descriptor), Type: Type, Contract: steps.Contract{Inputs: inputs, Outputs: outputs, Outcomes: []string{OutcomeApproved, OutcomeChangesRequested}, RequiresWorkspace: true, AcceptsAgentSettings: true},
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
			if err := validateChecks(input.Checks, *input.Candidate); err != nil {
				return nil, err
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

var candidateType = steps.JSONType[codevisit.CandidateRef](codevisit.CandidateTypeName, codevisit.ValidateCandidate)

func validateChecks(checks *githubci.CheckReport, candidate codevisit.CandidateRef) error {
	if checks == nil {
		return nil
	}
	if err := githubci.ValidateCheckReport(*checks); err != nil {
		return fmt.Errorf("CI report: %w", err)
	}
	if checks.CandidateCommit != candidate.Commit {
		return fmt.Errorf("CI result must describe the reviewed commit")
	}
	return nil
}
