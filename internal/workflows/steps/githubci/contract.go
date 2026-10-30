package githubci

import (
	"encoding/json"
	"fmt"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
	"github.com/ember-workbench/briquettes/pkg/github"
)

// Descriptor declares the typed exact-commit CI inspection inputs, outputs and completion evidence.
func Descriptor() steps.Descriptor {
	candidate := candidateType
	return steps.Descriptor{OutcomeState: outcomeState, Phases: activityPhases(), Operation: Operation, Contract: steps.Contract{Inputs: map[string]steps.Field{"candidate": {Type: candidate}}, Outputs: map[string]steps.ValueType{"candidate": candidate, "checks": CheckReportType, "feedback": steps.String}, Outcomes: []string{OutcomePending, OutcomePassed, OutcomeFailed}}, Input: func(inv steps.Invocation, fields map[string]json.RawMessage) (any, error) {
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
			return nil, fmt.Errorf("CI requires an exact GitHub commit SHA")
		}
		return input, nil
	}}
}

var candidateType = steps.JSONType[codevisit.CandidateRef](codevisit.CandidateTypeName, codevisit.ValidateCandidate)

func outcomeState(outcome string) steps.CompletionState {
	if outcome == OutcomeFailed {
		return steps.CompletionFailed
	}
	return steps.CompletionCompleted
}

// CheckReportType is the owning value contract shared by producers and consumers.
var CheckReportType = steps.JSONType[CheckReport]("checks", ValidateCheckReport)

// ValidateCheckReport requires a recognized status, exact candidate SHA and valid optional log artifact.
func ValidateCheckReport(report CheckReport) error {
	switch report.Status {
	case OutcomePending, OutcomePassed, OutcomeFailed:
	default:
		return fmt.Errorf("invalid check report status %q", report.Status)
	}
	if !github.ValidCommit(report.CandidateCommit) {
		return fmt.Errorf("check report requires an exact candidate SHA")
	}
	if report.LogArtifact != nil {
		if err := report.LogArtifact.Validate(); err != nil {
			return fmt.Errorf("check log artifact: %w", err)
		}
	}
	return nil
}
