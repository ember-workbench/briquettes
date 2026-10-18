package contracts

// CIInput inspects checks and statuses for one exact candidate commit.
type CIInput struct {
	Invocation
	Candidate CandidateRef `json:"candidate"`
}

// CICheckReport ties observed checks and statuses to one exact candidate.
type CICheckReport struct {
	Status          string       `json:"status"`
	Feedback        string       `json:"feedback"`
	CandidateCommit string       `json:"candidate_commit"`
	Results         []CICheck    `json:"results,omitempty"`
	LogArtifact     *ArtifactRef `json:"log_artifact,omitempty"`
}

// CIResult distinguishes an observed business outcome from activity errors.
// Feedback is an explicit export that a failed route can bind into coding.
type CIResult struct {
	Candidate CandidateRef  `json:"candidate"`
	Outcome   string        `json:"outcome"`
	Checks    CICheckReport `json:"checks"`
	Feedback  string        `json:"feedback"`
}

// CICheck describes one displayed result. Source distinguishes check runs from
// commit statuses; AppID identifies the app for check runs and is omitted for
// commit statuses. The report can be truncated for size.
type CICheck struct {
	Name       string `json:"name"`
	Source     string `json:"source"`
	AppID      int64  `json:"app_id,omitempty"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	URL        string `json:"url"`
}

const (
	CheckSourceRun          = "check-run"
	CheckSourceCommitStatus = "commit-status"
)
