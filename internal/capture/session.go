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
	"net/url"
	"sync"
	"time"

	"github.com/ember-workbench/briquettes/internal/agentconfig"
	"github.com/ember-workbench/briquettes/internal/harness"
	"github.com/ember-workbench/briquettes/internal/history"
)

const (
	semanticMediaType = "application/x-ndjson"
	metadataMediaType = "application/json"
	FinalizeTimeout   = 30 * time.Second
)

type RecordAppender interface {
	Append(context.Context, history.Record) error
	AppendContent(context.Context, history.Record, string, io.Reader, int64) error
}

type Factory struct {
	records RecordAppender
	model   history.Model
}

func NewFactory(records RecordAppender, model history.Model) *Factory {
	return &Factory{records: records, model: model}
}

type SessionInput struct {
	Runtime     *agentconfig.Runtime
	Correlation history.Correlation
	Provider    *history.ProviderReference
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
	model            history.Model
	mu               sync.Mutex
	factory          *Factory
	ctx              context.Context
	correlation      history.Correlation
	provider         *history.ProviderReference
	sequence         int64
	framer           lineFramer
	gap              captureGap
	degraded         bool
	diagnostic       string
	exited, finished bool
}

func (s *Session) ID() string { return s.correlation.SessionID }

func (s *Session) CaptureError(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.finished && err != nil {
		s.markDegraded(err)
	}
}

func (f *Factory) Begin(ctx context.Context, input SessionInput) (session *Session, resultErr error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	input.Correlation.SessionID = rand.Text()
	model := f.model
	if input.Runtime != nil {
		model.RequestedModel = input.Runtime.Model
		model.ReasoningEffort = input.Runtime.ReasoningEffort
		model.ReportedModel, model.ReportedSource = "", ""
		model.SelectionPolicy = history.ModelExplicit
		if model.Backend == harness.BackendMock {
			model.SelectionPolicy = history.ModelUnknown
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
		provider:    input.Provider,
	}
	s.framer = lineFramer{directory: input.Directory, emit: func(reader io.Reader, size, offset int64) error {
		source, format := s.protocol()
		record := s.record(source, format, s.protocolVersion(), history.StreamStdout, history.Body{})
		return s.persistContent(record, semanticMediaType, reader, size)
	}, discard: func(err error) {
		source, format := s.protocol()
		s.missing(s.record(source, format, s.protocolVersion(), history.StreamStdout, history.Body{}), err)
	}}
	if err := s.metadata(history.SessionStarted, history.SessionStart{Model: model}); err != nil {
		return nil, err
	}
	contextBody := struct {
		Prompt  string          `json:"prompt"`
		Schema  json.RawMessage `json:"schema"`
		Context json.RawMessage `json:"context,omitempty"`
	}{input.Prompt, input.Schema, input.Context}
	if err := s.metadata(history.SessionContext, contextBody); err != nil {
		return nil, err
	}
	if model.Backend == harness.BackendMock {
		if err := s.metadata(history.UsageReported, history.UsageReport{Scope: history.UsageScopeSession}); err != nil {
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
		return history.CodexVersion
	}
	return history.ModelUnknown
}

func (s *Session) protocol() (string, string) {
	if s.model.Backend == harness.BackendClaude {
		return history.SourceClaude, history.ClaudeJSONL
	}
	return history.SourceCodex, history.CodexJSONL
}

func (s *Session) record(source, format, version, stream string, body history.Body) history.Record {
	s.sequence++
	return history.Record{
		EnvelopeVersion: history.EnvelopeVersion,
		Correlation:     s.correlation,
		ID:              history.SessionRecordID(s.correlation.SessionID, s.sequence),
		Source:          source,
		Format:          format,
		FormatVersion:   version,
		CapturedAt:      time.Now().UTC(),
		Sequence:        s.sequence,
		Provider:        s.provider,
		Stream:          stream,
		Body:            body,
	}
}

func (s *Session) persistContent(record history.Record, media string, source io.Reader, size int64) error {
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
	record := s.record(history.SourceWorker, format, history.FormatVersion, "", history.Body{})
	return s.persistContent(record, metadataMediaType, bytes.NewReader(data), int64(len(data)))
}

func (s *Session) missing(record history.Record, err error) {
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
		slog.ErrorContext(s.ctx, "agent history capture degraded", "run_id", s.correlation.RunID, "session_id", s.correlation.SessionID, "error", err)
	}
}

func (s *Session) recoverGap() {
	if s.gap.Count == 0 {
		return
	}
	gap := s.gap
	if err := s.metadata(history.CaptureDegraded, gap); err == nil {
		s.gap = captureGap{}
	}
}

func (s *Session) Output(stream string, data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exited || s.finished {
		return
	}
	if stream != history.StreamStdout && stream != history.StreamStderr {
		s.markDegraded(fmt.Errorf("unknown capture stream"))
		return
	}
	s.recoverGap()
	if stream == history.StreamStdout {
		if err := s.framer.Write(data); err != nil {
			s.markDegraded(err)
		}
	}
}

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
	exit := history.ProcessExit{ExitCode: code, Canceled: errors.Is(processErr, context.Canceled) || errors.Is(processErr, context.DeadlineExceeded)}
	if processErr != nil {
		exit.Error = processErr.Error()
	}
	if err := s.metadata(history.ProcessExited, exit); err != nil {
		s.markDegraded(err)
	}
	s.exited = true
}

func (s *Session) Response(data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished {
		return
	}
	s.recoverGap()
	if err := s.content(history.ResponseReceived, data); err != nil {
		s.markDegraded(err)
	}
}

func (s *Session) Accept(validationErr error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished {
		return
	}
	s.recoverGap()
	acceptance := history.Acceptance{Accepted: validationErr == nil}
	if validationErr != nil {
		acceptance.Diagnostic = validationErr.Error()
	}
	if err := s.metadata(history.ResponseAccepted, acceptance); err != nil {
		s.markDegraded(err)
	}
}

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
	if err := s.metadata(history.SessionFinished, history.SessionEnd{CaptureComplete: !s.degraded, Diagnostic: s.diagnostic}); err != nil {
		s.markDegraded(err)
	}
	s.finished = true
}
