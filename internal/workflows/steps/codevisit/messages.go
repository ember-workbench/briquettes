package codevisit

import (
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// CheckoutInput selects a branch or exact candidate to prepare in the owning visit workspace.
type CheckoutInput struct {
	steps.Invocation
	Workspace     workspace.ID  `json:"workspace"`
	Repository    string        `json:"repository,omitempty"`
	BaseBranch    string        `json:"base_branch,omitempty"`
	WorkingBranch string        `json:"working_branch,omitempty"`
	Candidate     *CandidateRef `json:"candidate,omitempty"`
}

// CheckoutResult identifies the prepared workspace and pinned source candidate.
type CheckoutResult struct {
	Outcome   string       `json:"outcome"`
	Workspace workspace.ID `json:"workspace"`
	Candidate CandidateRef `json:"candidate"`
}

// CommitInput supplies an accepted commit message for the already-prepared workspace.
type CommitInput struct {
	steps.Invocation
	Workspace     workspace.ID `json:"workspace"`
	CommitMessage string       `json:"commit_message"`
}

// CommitResult identifies the committed candidate recovered or created by the phase.
type CommitResult struct {
	Outcome   string       `json:"outcome"`
	Candidate CandidateRef `json:"candidate"`
}

// PushInput selects the committed candidate to publish from the owning workspace.
type PushInput struct {
	steps.Invocation
	Workspace workspace.ID `json:"workspace"`
	Candidate CandidateRef `json:"candidate"`
}

// PushResult identifies the repository, branch and exact SHA successfully published.
type PushResult struct {
	Outcome       string `json:"outcome"`
	Repository    string `json:"repository"`
	WorkingBranch string `json:"working_branch"`
	Commit        string `json:"commit"`
}
