package githubci

import (
	"github.com/ember-workbench/briquettes/internal/artifact"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
)

// Input inspects checks and statuses for one exact candidate commit.
type Input struct {
	stepcontract.Invocation
	Candidate codevisit.CandidateRef `json:"candidate"`
}

// CheckReport ties observed checks and statuses to one exact candidate.
type CheckReport struct {
	Status          string        `json:"status"`
	Feedback        string        `json:"feedback"`
	CandidateCommit string        `json:"candidate_commit"`
	Results         []Check       `json:"results,omitempty"`
	LogArtifact     *artifact.Ref `json:"log_artifact,omitempty"`
}

// Result distinguishes an observed business outcome from activity errors.
// Feedback is an explicit export that a failed route can bind into coding.
type Result struct {
	Candidate codevisit.CandidateRef `json:"candidate"`
	Outcome   string                 `json:"outcome"`
	Checks    CheckReport            `json:"checks"`
	Feedback  string                 `json:"feedback"`
}

// Check describes one displayed result. Source distinguishes check runs from
// commit statuses; AppID identifies the app for check runs and is omitted for
// commit statuses. The report can be truncated for size.
type Check struct {
	Name       string `json:"name"`
	Source     string `json:"source"`
	AppID      int64  `json:"app_id,omitempty"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	URL        string `json:"url"`
}

const (
	// CheckSourceRun identifies evidence from a GitHub check run.
	CheckSourceRun = "check-run"
	// CheckSourceCommitStatus identifies evidence from a GitHub commit status.
	CheckSourceCommitStatus = "commit-status"
)
