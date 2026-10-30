package executions

import (
	"encoding/json"
	"time"
)

// Filter selects saved executions by repository, lifecycle state and publication cursor.
type Filter struct {
	Repository, Status string
	After              int64
	Limit              int
}

// Execution combines retained submission facts with observed progress and final results.
type Execution struct {
	ObservationScope  string          `json:"-"`
	PlanID            string          `json:"plan_id"`
	SubmittedAt       *time.Time      `json:"submitted_at,omitempty"`
	Error             string          `json:"error,omitempty"`
	ExecutionResult   *Result         `json:"execution_result,omitempty"`
	ExecutionProgress *Progress       `json:"execution_progress,omitempty"`
	StartedAt         *time.Time      `json:"started_at,omitempty"`
	ClosedAt          *time.Time      `json:"closed_at,omitempty"`
	ID                string          `json:"execution_id"`
	Repository        string          `json:"repository,omitempty"`
	Workflow          string          `json:"workflow,omitempty"`
	State             string          `json:"state"`
	RecordedCursor    string          `json:"recorded_cursor"`
	AcceptedSnapshot  json.RawMessage `json:"accepted_snapshot,omitempty"`
}

// Page contains saved executions and the cursor for the next page.
type Page struct {
	Items      []Execution `json:"items"`
	NextCursor string      `json:"next_cursor"`
}

// Visit describes one observed logical step visit within a Temporal execution.
type Visit struct {
	ID                  string          `json:"id"`
	Operation           string          `json:"operation"`
	State               string          `json:"state"`
	TemporalExecutionID string          `json:"temporal_execution_id"`
	StepID              string          `json:"step_id"`
	Visit               int             `json:"visit"`
	WorkerID            string          `json:"worker_id"`
	WorkerRevision      string          `json:"worker_revision,omitempty"`
	Result              json.RawMessage `json:"result,omitempty"`
}

// Attempt describes one activity attempt and its correlation to a logical visit.
type Attempt struct {
	VisitID             string          `json:"visit_id,omitempty"`
	Operation           string          `json:"operation,omitempty"`
	Phase               string          `json:"phase,omitempty"`
	WorkerObserved      bool            `json:"worker_observed,omitempty"`
	ID                  string          `json:"id"`
	TemporalExecutionID string          `json:"temporal_execution_id"`
	StepID              string          `json:"step_id,omitempty"`
	Visit               int             `json:"visit,omitempty"`
	WorkerID            string          `json:"worker_id,omitempty"`
	ActivityID          string          `json:"activity_id"`
	ActivityType        string          `json:"activity_type,omitempty"`
	Attempt             int             `json:"attempt"`
	State               string          `json:"state"`
	Details             json.RawMessage `json:"details,omitempty"`
}
