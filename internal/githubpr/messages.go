package githubpr

import (
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/gitops"
)

// Input publishes an already-pushed candidate; it never pushes implicitly.
type Input struct {
	execution.Invocation
	Candidate  gitops.CandidateRef `json:"candidate"`
	BaseBranch string              `json:"base_branch"`
	Title      string              `json:"title"`
	Body       string              `json:"body"`
}

// Result exports the reconciled PR URL for later steps and the job’s history.
type Result struct {
	Outcome string `json:"outcome"`
	URL     string `json:"url"`
}
