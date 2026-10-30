package events

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/ember-workbench/briquettes/internal/artifact"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
)

// EnvelopeVersion identifies the current immutable source-record envelope contract.
const EnvelopeVersion = 2

// Correlation links an observation to application, Temporal, activity and session identities.
type Correlation struct {
	ExecutionID         string `json:"execution_id"`
	TemporalExecutionID string `json:"temporal_execution_id,omitempty"`
	AttemptID           string `json:"attempt_id,omitempty"`
	SessionID           string `json:"session_id,omitempty"`
	StepID              string `json:"step_id,omitempty"`
	Visit               int    `json:"visit,omitempty"`
	WorkerID            string `json:"worker_id,omitempty"`
	WorkerRevision      string `json:"worker_revision,omitempty"`
	TraceID             string `json:"trace_id,omitempty"`
	SpanID              string `json:"span_id,omitempty"`
}

// TemporalReference retains raw provider identity separately from application correlation IDs.
type TemporalReference struct {
	Namespace  string `json:"namespace,omitempty"`
	WorkflowID string `json:"workflow_id,omitempty"`
	RunID      string `json:"run_id,omitempty"`
	ActivityID string `json:"activity_id,omitempty"`
	Attempt    int    `json:"attempt,omitempty"`
	EventID    int64  `json:"event_id,omitempty"`
}

// Body contains exactly one inline payload or immutable artifact reference and its byte size.
type Body struct {
	Inline   *[]byte       `json:"inline,omitempty"`
	Artifact *artifact.Ref `json:"artifact,omitempty"`
	Size     int64         `json:"size"`
}

// InlineBody constructs an inline body, preserving an empty payload as present bytes.
func InlineBody(data []byte) Body {
	if data == nil {
		data = []byte{}
	}
	return Body{Inline: &data, Size: int64(len(data))}
}

// Record wraps immutable source bytes with format, capture order and correlation metadata.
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
	Temporal        *TemporalReference `json:"temporal,omitempty"`
	Body            Body               `json:"body"`
}

// Validate checks envelope shape, body limits and consistency of provider correlation identities.
func (r Record) Validate() error {
	if r.EnvelopeVersion != EnvelopeVersion {
		return fmt.Errorf("%w: unsupported envelope version", ErrInvalid)
	}
	if !stepcontract.ValidID(r.ID) || !stepcontract.ValidID(r.ExecutionID) || r.CapturedAt.IsZero() || r.Sequence < 1 || r.Format == "" || len(r.Format) > FormatNameLimit || r.FormatVersion == "" || len(r.FormatVersion) > FormatVersionLimit {
		return fmt.Errorf("%w: identity, timestamp, sequence or format", ErrInvalid)
	}
	if r.Source != SourceWorker && r.Source != SourceCodex && r.Source != SourceClaude && r.Source != SourceTemporal {
		return fmt.Errorf("%w: source", ErrInvalid)
	}
	for _, id := range []string{r.TemporalExecutionID, r.AttemptID, r.SessionID, r.StepID, r.WorkerID} {
		if id != "" && !stepcontract.ValidID(id) {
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
	if p := r.Temporal; p != nil {
		if len(p.Namespace) > ProviderReferenceLimit || len(p.WorkflowID) > ProviderReferenceLimit || len(p.RunID) > ProviderReferenceLimit || len(p.ActivityID) > ProviderReferenceLimit || p.Attempt < 0 || p.EventID < 0 {
			return fmt.Errorf("%w: provider reference", ErrInvalid)
		}
		if p.RunID != "" && r.TemporalExecutionID != TemporalExecutionID(p.Namespace, r.ExecutionID, p.RunID) {
			return fmt.Errorf("%w: provider execution mismatch", ErrInvalid)
		}
		if p.WorkflowID != "" && p.WorkflowID != r.ExecutionID {
			return fmt.Errorf("%w: provider job mismatch", ErrInvalid)
		}
		if p.ActivityID != "" && p.Attempt > 0 && r.AttemptID != AttemptID(p.Namespace, r.ExecutionID, p.RunID, p.ActivityID, p.Attempt) {
			return fmt.Errorf("%w: provider attempt mismatch", ErrInvalid)
		}
	}
	return nil
}

// Processing describes the selected interpretation generation of one original record.
type Processing struct {
	Status           string `json:"status"`
	TransformVersion int    `json:"transform_version"`
	Generation       int    `json:"generation"`
	Diagnostic       string `json:"diagnostic,omitempty"`
}

// SourceDetail pairs an immutable original with its current processing state.
type SourceDetail struct {
	VisitID    string     `json:"visit_id,omitempty"`
	Record     Record     `json:"record"`
	Processing Processing `json:"processing"`
}

// Event is one normalized observation derived from a selected source-record generation.
type Event struct {
	VisitID string `json:"visit_id,omitempty"`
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

// Filter selects an execution's event feed after a publication cursor.
type Filter struct {
	ExecutionID, SessionID, AttemptID, Source, Type string
	IncludeRaw                                      bool
	OutputOnly                                      bool
	After                                           int64
	Limit                                           int
}

// EventPage contains normalized events and the next publication cursor.
type EventPage struct {
	Items      []Event `json:"items"`
	NextCursor string  `json:"next_cursor"`
}

// TemporalExecution describes one collected Temporal instance of an application execution.
type TemporalExecution struct {
	ID                string              `json:"temporal_execution_id"`
	ExecutionID       string              `json:"execution_id"`
	State             string              `json:"state"`
	Temporal          TemporalReference   `json:"temporal"`
	StartedAt         *time.Time          `json:"started_at,omitempty"`
	ClosedAt          *time.Time          `json:"closed_at,omitempty"`
	CollectionStatus  string              `json:"collection_status"`
	CollectionError   string              `json:"collection_error,omitempty"`
	PendingActivities *[]ActivitySnapshot `json:"pending_activities,omitempty"`
}

// Model separates requested model settings from model identity reported by the provider.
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

// Usage records known token counts without inventing values for missing usage evidence.
type Usage struct {
	Known                 bool   `json:"known"`
	Complete              bool   `json:"complete"`
	InputTokens           *int64 `json:"input_tokens,omitempty"`
	CachedInputTokens     *int64 `json:"cached_input_tokens,omitempty"`
	CacheWriteInputTokens *int64 `json:"cache_write_input_tokens,omitempty"`
	OutputTokens          *int64 `json:"output_tokens,omitempty"`
	ReasoningOutputTokens *int64 `json:"reasoning_output_tokens,omitempty"`
}

// Session summarizes an agent invocation's lifecycle, model, usage and capture completeness.
type Session struct {
	VisitID string `json:"visit_id,omitempty"`
	Correlation
	ID              string `json:"id"`
	State           string `json:"state"`
	Model           Model  `json:"model"`
	Usage           Usage  `json:"usage"`
	CaptureComplete bool   `json:"capture_complete"`
	CaptureFinished bool   `json:"capture_finished"`
	CaptureDegraded bool   `json:"capture_degraded"`
	Diagnostic      string `json:"diagnostic,omitempty"`
}

// ProcessingSummary counts source records by interpretation status.
type ProcessingSummary struct {
	Pending     int64 `json:"pending"`
	Failed      int64 `json:"failed"`
	Unsupported int64 `json:"unsupported"`
	Processed   int64 `json:"processed"`
}

// Projection changes are computed by transforms; repositories only persist them.
type Projection struct {
	Execution         *executionmodel.Execution
	TemporalExecution *TemporalExecution
	Visit             *executionmodel.Visit
	Attempt           *executionmodel.Attempt
	Session           *Session
	Visits            []executionmodel.Visit
	Order             *ProjectionOrder
}

// ProjectionOrder prevents interpretation of an earlier Temporal source from
// regressing a later state. Equal positions permit a replacement transform.
type ProjectionOrder struct {
	Sequence           int64
	ExecutionStartedAt time.Time
}

// TransformResult contains normalized events and projection updates computed from an original.
type TransformResult struct {
	Events     []Event
	Projection Projection
}
