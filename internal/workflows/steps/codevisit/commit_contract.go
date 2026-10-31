package codevisit

import (
	"encoding/json"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// CommitDescriptor exposes a local commit without implicit publication.
func CommitDescriptor() steps.Descriptor {
	return steps.Descriptor{Type: TypeCommit, Phases: steps.ActivityPhases(CommitWorkspaceActivity, CommitDescriptor),
		Contract: steps.Contract{RequiresWorkspace: true, Outcomes: []string{OutcomeCommitted, OutcomeUnchanged},
			Inputs:  map[string]steps.Field{"commit_title": {Type: steps.String}, "summary": {Type: steps.String}, "feedback": {Type: steps.String, Optional: true}},
			Outputs: map[string]steps.ValueType{"candidate": CandidateType, "workspace": workspace.ValueType},
		}, Input: func(inv steps.Invocation, fields map[string]json.RawMessage) (any, error) {
			values, err := decodeFields[struct {
				Title    string `json:"commit_title"`
				Summary  string `json:"summary"`
				Feedback string `json:"feedback,omitempty"`
			}](fields)
			if err != nil {
				return nil, err
			}
			message, err := FormatCommitMessage(values.Title, values.Summary, values.Feedback)
			if err != nil {
				return nil, err
			}
			return CommitInput{Invocation: inv, CommitMessage: message}, nil
		}}
}
