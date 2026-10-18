package contracts

// CIInput preserves the V1 workflow-specific activity message for recorded jobs.
// New workflow configuration uses CommitCIInput and rejects these selection fields.
type CIInput struct {
	Invocation
	Candidate    CandidateRef `json:"candidate"`
	Workflow     string       `json:"workflow"`
	Event        string       `json:"event"`
	RequiredJobs []string     `json:"required_jobs"`
}

// CICheckReport ties observed results to one exact candidate. Results holds V2
// checks/statuses; workflow/run/job fields remain for the V1 activity contract.
type CICheckReport struct {
	Status          string       `json:"status"`
	Feedback        string       `json:"feedback"`
	CandidateCommit string       `json:"candidate_commit"`
	Workflow        string       `json:"workflow,omitempty"`
	RunID           int64        `json:"run_id,omitempty"`
	RunAttempt      int          `json:"run_attempt,omitempty"`
	RunURL          string       `json:"run_url,omitempty"`
	Results         []CICheck    `json:"results,omitempty"`
	Jobs            []CIJob      `json:"jobs,omitempty"`
	LogArtifact     *ArtifactRef `json:"log_artifact,omitempty"`
}
type CIJob struct {
	Name       string `json:"name"`
	Conclusion string `json:"conclusion"`
	URL        string `json:"url"`
}

// CIResult distinguishes an observed business outcome from activity errors.
// Feedback is an explicit export that a failed route can bind into coding.
type CIResult struct {
	Candidate CandidateRef  `json:"candidate"`
	Outcome   string        `json:"outcome"`
	Checks    CICheckReport `json:"checks"`
	Feedback  string        `json:"feedback"`
}

// CommitCIInput is the repository-independent V2 inspection contract.
type CommitCIInput struct {
	Invocation
	Candidate CandidateRef `json:"candidate"`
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
