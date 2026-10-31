package capture

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/url"
	"sync"
	"time"

	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/harness"
)

const (
	semanticMediaType = "application/x-ndjson"
	metadataMediaType = "application/json"
	// FinalizeTimeout bounds final capture writes after the invocation context is canceled.
	FinalizeTimeout = 30 * time.Second
)

// RecordAppender durably appends attributable capture originals to private storage.
type RecordAppender interface {
	Append(context.Context, events.Record) error
	AppendContent(context.Context, events.Record, string, io.Reader, int64) error
}

// Factory begins capture sessions using caller-owned outbox storage and default model metadata.
type Factory struct {
	records  RecordAppender
	model    events.Model
	versions map[string]string
}

// NewFactory binds capture storage to the default model metadata.
func NewFactory(records RecordAppender, model events.Model, versions map[string]string) *Factory {
	return &Factory{records: records, model: model, versions: maps.Clone(versions)}
}

// SessionInput supplies resolved runtime, correlation and original prompt/schema/context bytes.
type SessionInput struct {
	Runtime     *agentconfig.Runtime
	Correlation events.Correlation
	Temporal    *events.TemporalReference
	Directory   string
	Prompt      string
	Schema      json.RawMessage
	Context     json.RawMessage
}

type captureGap struct {
	First      int64  `json:"first_missing_sequence"`
	Last       int64  `json:"last_missing_sequence"`
	Count      int64  `json:"missing_records"`
	Diagnostic string `json:"diagnostic"`
}

// Session serializes observed output order while the native process drains both
// pipes concurrently. Telemetry errors after Begin never become model retries.
type Session struct {
	model            events.Model
	mu               sync.Mutex
	factory          *Factory
	ctx              context.Context
	correlation      events.Correlation
	provider         *events.TemporalReference
	sequence         int64
	framer           lineFramer
	gap              captureGap
	degraded         bool
	diagnostic       string
	exited, finished bool
}

// ID returns the capture session's stable identity.
func (s *Session) ID() string { return s.correlation.SessionID }

// CaptureError marks an unfinished session as degraded by an output capture failure.
func (s *Session) CaptureError(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.finished && err != nil {
		s.markDegraded(err)
	}
}

// Begin creates a session and durably records its start and supplied execution context.
func (f *Factory) Begin(ctx context.Context, input SessionInput) (session *Session, resultErr error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	input.Correlation.SessionID = rand.Text()
	model := f.model
	if input.Runtime != nil {
		if model.Backend != harness.BackendMock {
			if model.Backend != input.Runtime.Harness {
				model.CLIVersion = events.ModelUnknown
			}
			model.Backend = input.Runtime.Harness
			if version := f.versions[model.Backend]; version != "" {
				model.CLIVersion = version
			}
		}
		model.RequestedModel = input.Runtime.Model
		model.ReasoningEffort = input.Runtime.ReasoningEffort
		model.ReportedModel, model.ReportedSource = "", ""
		model.SelectionPolicy = events.ModelExplicit
		if model.Backend == harness.BackendMock {
			model.SelectionPolicy = events.ModelUnknown
		}
		if provider, err := url.Parse(input.Runtime.Provider.URL); err == nil {
			model.Provider = provider.Scheme + "://" + provider.Host
		}
	}
	s := &Session{
		model:       model,
		factory:     f,
		ctx:         ctx,
		correlation: input.Correlation,
		provider:    input.Temporal,
	}
	s.framer = lineFramer{directory: input.Directory, emit: func(reader io.Reader, size, offset int64) error {
		source, format := s.protocol()
		record := s.record(source, format, s.protocolVersion(), events.StreamStdout, events.Body{})
		return s.persistContent(record, semanticMediaType, reader, size)
	}, discard: func(err error) {
		source, format := s.protocol()
		s.missing(s.record(source, format, s.protocolVersion(), events.StreamStdout, events.Body{}), err)
	}}
	if err := s.metadata(events.SessionStarted, events.SessionStart{Model: model}); err != nil {
		return nil, err
	}
	contextBody := struct {
		Prompt  string          `json:"prompt"`
		Schema  json.RawMessage `json:"schema"`
		Context json.RawMessage `json:"context,omitempty"`
	}{input.Prompt, input.Schema, input.Context}
	if err := s.metadata(events.SessionContext, contextBody); err != nil {
		return nil, err
	}
	if model.Backend == harness.BackendMock {
		if err := s.metadata(events.UsageReported, events.UsageReport{Scope: events.UsageScopeSession}); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Session) protocolVersion() string {
	if (s.model.Backend == harness.BackendCodex || s.model.Backend == harness.BackendClaude) && s.model.CLIVersion != "" {
		return s.model.CLIVersion
	}
	if s.model.Backend == harness.BackendMock {
		return events.CodexVersion
	}
	return events.ModelUnknown
}

func (s *Session) protocol() (string, string) {
	if s.model.Backend == harness.BackendClaude {
		return events.SourceClaude, events.ClaudeJSONL
	}
	return events.SourceCodex, events.CodexJSONL
}

func (s *Session) record(source, format, version, stream string, body events.Body) events.Record {
	s.sequence++
	return events.Record{
		EnvelopeVersion: events.EnvelopeVersion,
		Correlation:     s.correlation,
		ID:              events.SessionRecordID(s.correlation.SessionID, s.sequence),
		Source:          source,
		Format:          format,
		FormatVersion:   version,
		CapturedAt:      time.Now().UTC(),
		Sequence:        s.sequence,
		Temporal:        s.provider,
		Stream:          stream,
		Body:            body,
	}
}

func (s *Session) persistContent(record events.Record, media string, source io.Reader, size int64) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), FinalizeTimeout)
	defer cancel()
	err := s.factory.records.AppendContent(ctx, record, media, source, size)
	if err != nil {
		s.missing(record, err)
	}
	return err
}

func (s *Session) metadata(format string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return s.content(format, data)
}

func (s *Session) content(format string, data []byte) error {
	record := s.record(events.SourceWorker, format, events.FormatVersion, "", events.Body{})
	return s.persistContent(record, metadataMediaType, bytes.NewReader(data), int64(len(data)))
}

func (s *Session) missing(record events.Record, err error) {
	if s.gap.First == 0 {
		s.gap.First = record.Sequence
	}
	s.gap.Last = record.Sequence
	s.gap.Count++
	s.gap.Diagnostic = err.Error()
	s.markDegraded(err)
}

func (s *Session) markDegraded(err error) {
	changed := !s.degraded || s.diagnostic != err.Error()
	s.degraded = true
	s.diagnostic = err.Error()
	if changed {
		slog.ErrorContext(s.ctx, "agent history capture degraded", "execution_id", s.correlation.ExecutionID, "session_id", s.correlation.SessionID, "error", err)
	}
}

func (s *Session) recoverGap() {
	if s.gap.Count == 0 {
		return
	}
	gap := s.gap
	if err := s.metadata(events.CaptureDegraded, gap); err == nil {
		s.gap = captureGap{}
	}
}

// Output frames native stdout/stderr into attributable original records.
func (s *Session) Output(stream string, data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exited || s.finished {
		return
	}
	if stream != events.StreamStdout && stream != events.StreamStderr {
		s.markDegraded(fmt.Errorf("unknown capture stream"))
		return
	}
	s.recoverGap()
	if stream == events.StreamStdout {
		if err := s.framer.Write(data); err != nil {
			s.markDegraded(err)
		}
	}
}

// ProcessExited records the observed native process exit.
func (s *Session) ProcessExited(code *int, processErr error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exited || s.finished {
		return
	}
	if err := s.framer.flush(); err != nil {
		s.markDegraded(err)
	}
	s.recoverGap()
	exit := events.ProcessExit{ExitCode: code, Canceled: errors.Is(processErr, context.Canceled) || errors.Is(processErr, context.DeadlineExceeded)}
	if processErr != nil {
		exit.Error = processErr.Error()
	}
	if err := s.metadata(events.ProcessExited, exit); err != nil {
		s.markDegraded(err)
	}
	s.exited = true
}

// Response retains the final agent response as original bytes.
func (s *Session) Response(data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished {
		return
	}
	s.recoverGap()
	if err := s.content(events.ResponseReceived, data); err != nil {
		s.markDegraded(err)
	}
}

// Accept records whether the owning step accepted the agent answer.
func (s *Session) Accept(validationErr error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished {
		return
	}
	s.recoverGap()
	acceptance := events.Acceptance{Accepted: validationErr == nil}
	if validationErr != nil {
		acceptance.Diagnostic = validationErr.Error()
	}
	if err := s.metadata(events.ResponseAccepted, acceptance); err != nil {
		s.markDegraded(err)
	}
}

// Finish finalizes pending streams and records terminal capture completeness.
func (s *Session) Finish() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished {
		return
	}
	s.recoverGap()
	if !s.exited {
		s.markDegraded(fmt.Errorf("process exit was not observed"))
		if err := s.framer.flush(); err != nil {
			s.markDegraded(err)
		}
	}
	if err := s.metadata(events.SessionFinished, events.SessionEnd{CaptureComplete: !s.degraded, Diagnostic: s.diagnostic}); err != nil {
		s.markDegraded(err)
	}
	s.finished = true
}
