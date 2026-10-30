package githubpr

import (
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
)

// Input publishes an already-pushed candidate; it never pushes implicitly.
type Input struct {
	stepcontract.Invocation
	Candidate  codevisit.CandidateRef `json:"candidate"`
	BaseBranch string                 `json:"base_branch"`
	Title      string                 `json:"title"`
	Body       string                 `json:"body"`
}

// Result exports the reconciled PR URL for later steps and the job’s events.
type Result struct {
	Outcome string `json:"outcome"`
	URL     string `json:"url"`
}
