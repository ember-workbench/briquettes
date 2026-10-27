package history

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/execution"
)

const EnvelopeVersion = 1

type Correlation struct {
	RunID          string `json:"run_id"`
	ExecutionID    string `json:"execution_id,omitempty"`
	AttemptID      string `json:"attempt_id,omitempty"`
	SessionID      string `json:"session_id,omitempty"`
	StepID         string `json:"step_id,omitempty"`
	Visit          int    `json:"visit,omitempty"`
	WorkerID       string `json:"worker_id,omitempty"`
	WorkerRevision string `json:"worker_revision,omitempty"`
	TraceID        string `json:"trace_id,omitempty"`
	SpanID         string `json:"span_id,omitempty"`
}

type ProviderReference struct {
	Namespace  string `json:"namespace,omitempty"`
	WorkflowID string `json:"workflow_id,omitempty"`
	RunID      string `json:"run_id,omitempty"`
	ActivityID string `json:"activity_id,omitempty"`
	Attempt    int    `json:"attempt,omitempty"`
	EventID    int64  `json:"event_id,omitempty"`
}

type Body struct {
	Inline   *[]byte       `json:"inline,omitempty"`
	Artifact *artifact.Ref `json:"artifact,omitempty"`
	Size     int64         `json:"size"`
}

func InlineBody(data []byte) Body {
	if data == nil {
		data = []byte{}
	}
	return Body{Inline: &data, Size: int64(len(data))}
}

type Record struct {
	Correlation
	EnvelopeVersion int                `json:"envelope_version"`
	ID              string             `json:"id"`
	Source          string             `json:"source"`
	Format          string             `json:"format"`
	FormatVersion   string             `json:"format_version"`
	CapturedAt      time.Time          `json:"captured_at"`
	Sequence        int64              `json:"sequence"`
	Stream          string             `json:"stream,omitempty"`
	Provider        *ProviderReference `json:"provider,omitempty"`
	Body            Body               `json:"body"`
}

func (r Record) Validate() error {
	if r.EnvelopeVersion != EnvelopeVersion {
		return fmt.Errorf("%w: unsupported envelope version", ErrInvalid)
	}
	if !execution.ValidID(r.ID) || !execution.ValidID(r.RunID) || r.CapturedAt.IsZero() || r.Sequence < 1 || r.Format == "" || len(r.Format) > FormatNameLimit || r.FormatVersion == "" || len(r.FormatVersion) > FormatVersionLimit {
		return fmt.Errorf("%w: identity, timestamp, sequence or format", ErrInvalid)
	}
	if r.Source != SourceWorker && r.Source != SourceCodex && r.Source != SourceClaude && r.Source != SourceScheduler {
		return fmt.Errorf("%w: source", ErrInvalid)
	}
	for _, id := range []string{r.ExecutionID, r.AttemptID, r.SessionID, r.StepID, r.WorkerID} {
		if id != "" && !execution.ValidID(id) {
			return fmt.Errorf("%w: correlation identity", ErrInvalid)
		}
	}
	if r.Visit < 0 || (r.Stream != "" && r.Stream != "stdout" && r.Stream != "stderr") || r.Body.Size < 0 {
		return fmt.Errorf("%w: visit, stream or size", ErrInvalid)
	}
	for _, value := range []string{r.WorkerRevision, r.TraceID, r.SpanID} {
		if len(value) > EnvelopeMetadataLimit {
			return fmt.Errorf("%w: oversized correlation metadata", ErrInvalid)
		}
	}
	if (r.Body.Inline == nil) == (r.Body.Artifact == nil) {
		return fmt.Errorf("%w: exactly one inline body or artifact is required", ErrInvalid)
	}
	if r.Body.Inline != nil {
		if int64(len(*r.Body.Inline)) != r.Body.Size {
			return fmt.Errorf("%w: body size mismatch", ErrInvalid)
		}
		if r.Body.Size > InlineBodyLimit {
			return ErrTooLarge
		}
	}
	if r.Body.Artifact != nil {
		if err := r.Body.Artifact.Validate(); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalid, err)
		}
	}
	if p := r.Provider; p != nil {
		if len(p.Namespace) > ProviderReferenceLimit || len(p.WorkflowID) > ProviderReferenceLimit || len(p.RunID) > ProviderReferenceLimit || len(p.ActivityID) > ProviderReferenceLimit || p.Attempt < 0 || p.EventID < 0 {
			return fmt.Errorf("%w: provider reference", ErrInvalid)
		}
		if p.RunID != "" && r.ExecutionID != ExecutionID(p.Namespace, r.RunID, p.RunID) {
			return fmt.Errorf("%w: provider execution mismatch", ErrInvalid)
		}
		if p.WorkflowID != "" && p.WorkflowID != r.RunID {
			return fmt.Errorf("%w: provider job mismatch", ErrInvalid)
		}
		if p.ActivityID != "" && p.Attempt > 0 && r.AttemptID != AttemptID(p.Namespace, r.RunID, p.RunID, p.ActivityID, p.Attempt) {
			return fmt.Errorf("%w: provider attempt mismatch", ErrInvalid)
		}
	}
	return nil
}

type Processing struct {
	Status           string `json:"status"`
	TransformVersion int    `json:"transform_version"`
	Generation       int    `json:"generation"`
	Diagnostic       string `json:"diagnostic,omitempty"`
}

type SourceDetail struct {
	Record     Record     `json:"record"`
	Processing Processing `json:"processing"`
}

type Event struct {
	Correlation
	Generation       int             `json:"generation"`
	TransformVersion int             `json:"transform_version"`
	Cursor           string          `json:"cursor"`
	ID               string          `json:"id"`
	SourceRecordID   string          `json:"source_record_id"`
	SourceSequence   int64           `json:"source_sequence"`
	Source           string          `json:"source"`
	Type             string          `json:"type"`
	OccurredAt       *time.Time      `json:"occurred_at,omitempty"`
	ReceivedAt       time.Time       `json:"received_at"`
	Payload          json.RawMessage `json:"payload"`
	RawOutput        bool            `json:"raw_output"`
}

type Filter struct {
	RunID, SessionID, AttemptID, Source, Type string
	IncludeRaw                                bool
	After                                     int64
	Limit                                     int
}
type EventPage struct {
	Items      []Event `json:"items"`
	NextCursor string  `json:"next_cursor"`
}
type RunFilter struct {
	Repository, Status string
	After              int64
	Limit              int
}
type Run struct {
	PlanID            string              `json:"plan_id"`
	SubmittedAt       *time.Time          `json:"submitted_at,omitempty"`
	Error             string              `json:"error,omitempty"`
	ExecutionResult   *execution.Result   `json:"execution_result,omitempty"`
	ExecutionProgress *execution.Progress `json:"execution_progress,omitempty"`
	StartedAt         *time.Time          `json:"started_at,omitempty"`
	ClosedAt          *time.Time          `json:"closed_at,omitempty"`
	ID                string              `json:"run_id"`
	Repository        string              `json:"repository,omitempty"`
	Workflow          string              `json:"workflow,omitempty"`
	State             string              `json:"state"`
	RecordedCursor    string              `json:"recorded_cursor"`
	AcceptedSnapshot  json.RawMessage     `json:"accepted_snapshot,omitempty"`
}
type RunPage struct {
	Items      []Run  `json:"items"`
	NextCursor string `json:"next_cursor"`
}
type Execution struct {
	ID                string              `json:"id"`
	RunID             string              `json:"run_id"`
	State             string              `json:"state"`
	Provider          ProviderReference   `json:"provider"`
	StartedAt         *time.Time          `json:"started_at,omitempty"`
	ClosedAt          *time.Time          `json:"closed_at,omitempty"`
	CollectionStatus  string              `json:"collection_status"`
	CollectionError   string              `json:"collection_error,omitempty"`
	PendingActivities *[]ActivitySnapshot `json:"pending_activities,omitempty"`
}
type Visit struct {
	Operation      string          `json:"operation"`
	State          string          `json:"state"`
	ExecutionID    string          `json:"execution_id"`
	StepID         string          `json:"step_id"`
	Visit          int             `json:"visit"`
	WorkerID       string          `json:"worker_id"`
	WorkerRevision string          `json:"worker_revision,omitempty"`
	Result         json.RawMessage `json:"result,omitempty"`
}
type Attempt struct {
	Operation      string          `json:"operation,omitempty"`
	Phase          string          `json:"phase,omitempty"`
	WorkerObserved bool            `json:"worker_observed,omitempty"`
	ID             string          `json:"id"`
	ExecutionID    string          `json:"execution_id"`
	StepID         string          `json:"step_id,omitempty"`
	Visit          int             `json:"visit,omitempty"`
	WorkerID       string          `json:"worker_id,omitempty"`
	ActivityID     string          `json:"activity_id"`
	ActivityType   string          `json:"activity_type,omitempty"`
	Attempt        int             `json:"attempt"`
	State          string          `json:"state"`
	Details        json.RawMessage `json:"details,omitempty"`
}
type Model struct {
	Backend         string `json:"backend"`
	CLIVersion      string `json:"cli_version"`
	SelectionPolicy string `json:"selection_policy"`
	RequestedModel  string `json:"requested_model,omitempty"`
	ReportedModel   string `json:"reported_model,omitempty"`
	ReportedSource  string `json:"reported_source,omitempty"`
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
	Provider        string `json:"provider,omitempty"`
}
type Usage struct {
	Known                 bool   `json:"known"`
	Complete              bool   `json:"complete"`
	InputTokens           *int64 `json:"input_tokens,omitempty"`
	CachedInputTokens     *int64 `json:"cached_input_tokens,omitempty"`
	CacheWriteInputTokens *int64 `json:"cache_write_input_tokens,omitempty"`
	OutputTokens          *int64 `json:"output_tokens,omitempty"`
	ReasoningOutputTokens *int64 `json:"reasoning_output_tokens,omitempty"`
}
type Session struct {
	Correlation
	ID              string `json:"id"`
	State           string `json:"state"`
	Model           Model  `json:"model"`
	Usage           Usage  `json:"usage"`
	CaptureComplete bool   `json:"capture_complete"`
	Diagnostic      string `json:"diagnostic,omitempty"`
}
type ProcessingSummary struct {
	Pending     int64 `json:"pending"`
	Failed      int64 `json:"failed"`
	Unsupported int64 `json:"unsupported"`
	Processed   int64 `json:"processed"`
}
type RunHistory struct {
	Run        Run               `json:"run"`
	Executions []Execution       `json:"executions"`
	Visits     []Visit           `json:"visits"`
	Attempts   []Attempt         `json:"attempts"`
	Sessions   []Session         `json:"sessions"`
	Processing ProcessingSummary `json:"processing"`
}

// Projection changes are computed by transforms; repositories only persist them.
type Projection struct {
	Run       *Run
	Execution *Execution
	Visit     *Visit
	Attempt   *Attempt
	Session   *Session
	Visits    []Visit
	Order     *ProjectionOrder
}

// ProjectionOrder prevents interpretation of an earlier scheduler source from
// regressing a later state. Equal positions permit a replacement transform.
type ProjectionOrder struct {
	Sequence           int64
	ExecutionStartedAt time.Time
}
type TransformResult struct {
	Events     []Event
	Projection Projection
}
