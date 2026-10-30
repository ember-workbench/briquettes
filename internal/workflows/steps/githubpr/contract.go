package githubpr

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/pkg/git"
	"github.com/ember-workbench/briquettes/pkg/github"
)

// Descriptor declares the typed pull request reconciliation inputs, outputs and completion evidence.
func Descriptor() steps.Descriptor {
	return steps.Descriptor{Phases: activityPhases(), Operation: Operation, Contract: steps.Contract{Inputs: map[string]steps.Field{"candidate": {Type: candidateType}, "base_branch": {Type: steps.String}, "title": {Type: steps.String}, "body": {Type: steps.String}}, Outputs: map[string]steps.ValueType{"url": steps.String}, Outcomes: []string{OutcomeCompleted}}, Input: func(inv steps.Invocation, fields map[string]json.RawMessage) (any, error) {
		var input Input
		data, err := json.Marshal(fields)
		if err != nil {
			return nil, err
		}
		if err := steps.Decode(data, &input); err != nil {
			return nil, err
		}
		input.Invocation = inv
		if !github.ValidCommit(input.Candidate.Commit) {
			return nil, fmt.Errorf("PR requires an exact GitHub commit SHA")
		}
		if !git.ValidBranch(input.BaseBranch) || input.BaseBranch == input.Candidate.WorkingBranch || strings.TrimSpace(input.Title) == "" {
			return nil, fmt.Errorf("invalid PR base branch or title")
		}
		return input, nil
	}}
}

var candidateType = steps.JSONType[codevisit.CandidateRef](codevisit.CandidateTypeName, codevisit.ValidateCandidate)
