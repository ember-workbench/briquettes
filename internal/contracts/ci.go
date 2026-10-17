package contracts

type CIInput struct {
	Invocation
	Candidate    CandidateRef `json:"candidate"`
	Workflow     string       `json:"workflow"`
	Event        string       `json:"event"`
	RequiredJobs []string     `json:"required_jobs"`
}

type CICheckReport struct {
	Status          string       `json:"status"`
	Feedback        string       `json:"feedback"`
	CandidateCommit string       `json:"candidate_commit"`
	Workflow        string       `json:"workflow"`
	RunID           int64        `json:"run_id,omitempty"`
	RunAttempt      int          `json:"run_attempt,omitempty"`
	RunURL          string       `json:"run_url,omitempty"`
	Jobs            []CIJob      `json:"jobs,omitempty"`
	LogArtifact     *ArtifactRef `json:"log_artifact,omitempty"`
}
type CIJob struct {
	Name       string `json:"name"`
	Conclusion string `json:"conclusion"`
	URL        string `json:"url"`
}
type CIResult struct {
	Outcome  string        `json:"outcome"`
	Checks   CICheckReport `json:"checks"`
	Feedback string        `json:"feedback"`
}
