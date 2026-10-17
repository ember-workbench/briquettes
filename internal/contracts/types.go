package contracts

const DefaultTask = "Implement Slugify(text string) string in slugify.go according to the README."

// Job is the input recorded when a Temporal workflow starts. MaxRounds bounds
// review-driven revisions; infrastructure retry limits are configured separately.
type Job struct {
	ID          string            `json:"job_id"`
	Task        string            `json:"task"`
	MaxRounds   int               `json:"max_rounds"`
	Workflow    string            `json:"workflow,omitempty"`
	Inputs      map[string]string `json:"inputs,omitempty"`
	MessageText string            `json:"-"`
}

// Candidate identifies a completed coding round. Temporal persists this metadata,
// while Repo and its Git objects remain in the shared Docker volume.
type Candidate struct {
	Repo       string `json:"repo"`
	Commit     string `json:"commit"`
	BaseCommit string `json:"base_commit"`
	Round      int    `json:"round"`
	Summary    string `json:"summary"`
	PatchURL   string `json:"patch_url"`
}

// Review is an application decision. Rejection is normal workflow data, not an
// activity failure, and sends actionable feedback into the next coding round.
type Review struct {
	Approved bool   `json:"approved"`
	Feedback string `json:"feedback"`
}

// CodeInput starts from the original project or the previous completed candidate.
// A partially edited workspace from an interrupted attempt is never the input.
type CodeInput struct {
	Job      Job        `json:"job"`
	Round    int        `json:"round"`
	Previous *Candidate `json:"previous,omitempty"`
	Feedback string     `json:"feedback"`
}

type ReviewInput struct {
	Job       Job       `json:"job"`
	Candidate Candidate `json:"candidate"`
}

type RoundResult struct {
	Candidate Candidate `json:"candidate"`
	Review    Review    `json:"review"`
}

// Result is the final factory report. A workflow can complete successfully with
// outcome changes_requested when it exhausts its review budget without approval.
type Result struct {
	Outcome   string        `json:"outcome"`
	Candidate Candidate     `json:"candidate"`
	History   []RoundResult `json:"history"`
}

// Progress is queryable reporting state. The Go workflow's control flow drives
// transitions; assigning Stage does not schedule work or persist an external file.
type Progress struct {
	Stage string `json:"stage"`
	Round int    `json:"round"`
}

// JobStatus combines Temporal's execution state with the factory's progress/result.
type JobStatus struct {
	ID                string             `json:"job_id"`
	State             string             `json:"state"`
	Progress          *Progress          `json:"progress,omitempty"`
	Result            *Result            `json:"result,omitempty"`
	Error             string             `json:"error,omitempty"`
	ExecutionResult   *ExecutionResult   `json:"execution_result,omitempty"`
	ExecutionProgress *ExecutionProgress `json:"execution_progress,omitempty"`
}
