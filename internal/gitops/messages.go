package gitops

import (
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

// CandidateRef identifies an exact commit in a Git repository.
type CandidateRef struct {
	Repository    string `json:"repository"`
	BaseCommit    string `json:"base_commit"`
	Commit        string `json:"commit"`
	WorkingBranch string `json:"working_branch"`
}

type CheckoutInput struct {
	execution.Invocation
	Workspace     workspace.ID  `json:"workspace"`
	Repository    string        `json:"repository,omitempty"`
	BaseBranch    string        `json:"base_branch,omitempty"`
	WorkingBranch string        `json:"working_branch,omitempty"`
	Candidate     *CandidateRef `json:"candidate,omitempty"`
}
type CheckoutResult struct {
	Outcome   string       `json:"outcome"`
	Workspace workspace.ID `json:"workspace"`
	Candidate CandidateRef `json:"candidate"`
}
type CommitInput struct {
	execution.Invocation
	Workspace     workspace.ID `json:"workspace"`
	CommitMessage string       `json:"commit_message"`
}
type CommitResult struct {
	Outcome   string       `json:"outcome"`
	Candidate CandidateRef `json:"candidate"`
}
type PushInput struct {
	execution.Invocation
	Workspace workspace.ID `json:"workspace"`
	Candidate CandidateRef `json:"candidate"`
}
type PushResult struct {
	Outcome       string `json:"outcome"`
	Repository    string `json:"repository"`
	WorkingBranch string `json:"working_branch"`
	Commit        string `json:"commit"`
}
