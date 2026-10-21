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
	"os"
	"sync"
	"time"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/harness"
	"github.com/ember-workbench/briquettes/internal/history"
)

const (
	streamTempPattern = ".stream-"
	streamMediaType   = "application/octet-stream"
	semanticMediaType = "application/x-ndjson"
	metadataMediaType = "application/json"
	FinalizeTimeout   = 30 * time.Second
)

type RecordAppender interface {
	Append(context.Context, history.Record) error
}

type Factory struct {
	records RecordAppender
	bodies  *artifact.Store
	model   history.Model
	mirror  *Mirror
}

func NewFactory(records RecordAppender, bodies *artifact.Store, model history.Model, mirror *Mirror) *Factory {
	return &Factory{
		records: records,
		bodies:  bodies,
		model:   model,
		mirror:  mirror,
	}
}

type SessionInput struct {
	Correlation history.Correlation
	Provider    *history.ProviderReference
	Directory   string
	Prompt      string
	Schema      json.RawMessage
	Context     json.RawMessage
}

type capturedStream struct {
	file   *os.File
	failed bool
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
	mu               sync.Mutex
	factory          *Factory
	ctx              context.Context
	correlation      history.Correlation
	provider         *history.ProviderReference
	sequence         int64
	streams          map[string]*capturedStream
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
	s := &Session{
		factory:     f,
		ctx:         ctx,
		correlation: input.Correlation,
		provider:    input.Provider,
		streams:     make(map[string]*capturedStream),
	}
	defer func() {
		if resultErr != nil {
			resultErr = errors.Join(resultErr, s.closeStreams())
		}
	}()
	for _, stream := range []string{history.StreamStdout, history.StreamStderr} {
		file, err := os.CreateTemp(input.Directory, streamTempPattern)
		if err != nil {
			return nil, err
		}
		s.streams[stream] = &capturedStream{file: file}
	}
	s.framer = lineFramer{directory: input.Directory, emit: func(reader io.Reader, size, offset int64) error {
		body, err := s.body(reader, size, semanticMediaType)
		if err != nil {
			return err
		}
		record := s.record(history.SourceCodex, history.CodexJSONL, s.protocolVersion(), history.StreamStdout, body)
		if err := f.mirror.Reference(record, offset); err != nil {
			s.markDegraded(err)
		}
		return s.persist(record)
	}}
	if err := s.metadata(history.SessionStarted, history.SessionStart{Model: f.model}); err != nil {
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
	if f.model.Backend == harness.BackendMock {
		if err := s.metadata(history.UsageReported, history.UsageReport{Scope: history.UsageScopeSession}); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Session) protocolVersion() string {
	if s.factory.model.Backend == harness.BackendCodex && s.factory.model.CLIVersion != "" {
		return s.factory.model.CLIVersion
	}
	if s.factory.model.Backend == harness.BackendMock {
		return history.CodexVersion
	}
	return history.ModelUnknown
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

func (s *Session) body(reader io.Reader, size int64, mediaType string) (history.Body, error) {
	if size <= history.InlineBodyLimit {
		data, err := io.ReadAll(io.LimitReader(reader, size+1))
		if err != nil {
			return history.Body{}, err
		}
		if int64(len(data)) != size {
			return history.Body{}, fmt.Errorf("capture body size mismatch")
		}
		return history.InlineBody(data), nil
	}
	ctx := s.ctx
	if ctx.Err() != nil {
		ctx = context.WithoutCancel(ctx)
	}
	ctx, cancel := context.WithTimeout(ctx, FinalizeTimeout)
	defer cancel()
	ref, err := s.factory.bodies.Put(ctx, s.correlation.JobID, mediaType, reader)
	if err != nil {
		return history.Body{}, err
	}
	return history.Body{Artifact: &ref, Size: size}, nil
}

func (s *Session) metadata(format string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return s.content(format, data)
}

func (s *Session) content(format string, data []byte) error {
	body, bodyErr := s.body(bytes.NewReader(data), int64(len(data)), metadataMediaType)
	if bodyErr != nil {
		body.Size = int64(len(data))
	}
	record := s.record(history.SourceWorker, format, history.FormatVersion, "", body)
	if err := s.factory.mirror.Contents(record, bytes.NewReader(data)); err != nil {
		s.markDegraded(err)
	}
	if bodyErr != nil {
		s.missing(record, bodyErr)
		return bodyErr
	}
	return s.persist(record)
}

func (s *Session) persist(record history.Record) error {
	err := s.factory.records.Append(context.WithoutCancel(s.ctx), record)
	if err != nil {
		s.missing(record, err)
	}
	return err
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
		slog.ErrorContext(s.ctx, "agent history capture degraded", "job_id", s.correlation.JobID, "session_id", s.correlation.SessionID, "error", err)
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
	state, ok := s.streams[stream]
	if !ok {
		s.markDegraded(fmt.Errorf("unknown capture stream"))
		return
	}
	s.recoverGap()
	if !state.failed {
		if n, err := state.file.Write(data); err != nil || n != len(data) {
			state.failed = true
			if err == nil {
				err = io.ErrShortWrite
			}
			s.markDegraded(err)
		}
	}
	for len(data) > 0 {
		size := min(len(data), RawChunkSize)
		chunk := data[:size]
		data = data[size:]
		record := s.record(history.SourceWorker, history.OutputChunk, history.FormatVersion, stream, history.InlineBody(chunk))
		if err := s.factory.mirror.Contents(record, bytes.NewReader(chunk)); err != nil {
			s.markDegraded(err)
		}
		_ = s.persist(record) // persist records the diagnostic; keep draining on failure.
		if stream == history.StreamStdout {
			if err := s.framer.Write(chunk); err != nil {
				s.markDegraded(err)
			}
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
	ctx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), FinalizeTimeout)
	defer cancel()
	refs := make(map[string]artifact.Ref)
	for _, name := range []string{history.StreamStdout, history.StreamStderr} {
		stream := s.streams[name]
		if stream.failed {
			continue
		}
		if _, err := stream.file.Seek(0, io.SeekStart); err != nil {
			s.markDegraded(err)
			continue
		}
		ref, err := s.factory.bodies.Put(ctx, s.correlation.JobID, streamMediaType, stream.file)
		if err != nil {
			s.markDegraded(err)
			continue
		}
		refs[name] = ref
	}
	if err := s.metadata(history.StreamsCompleted, refs); err != nil {
		s.markDegraded(err)
	}
	exit := history.ProcessExit{ExitCode: code, Canceled: errors.Is(processErr, context.Canceled) || errors.Is(processErr, context.DeadlineExceeded)}
	if processErr != nil {
		exit.Error = processErr.Error()
	}
	if err := s.metadata(history.ProcessExited, exit); err != nil {
		s.markDegraded(err)
	}
	if err := s.closeStreams(); err != nil {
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
		if err := s.closeStreams(); err != nil {
			s.markDegraded(err)
		}
	}
	if err := s.metadata(history.SessionFinished, history.SessionEnd{CaptureComplete: !s.degraded, Diagnostic: s.diagnostic}); err != nil {
		s.markDegraded(err)
	}
	s.finished = true
}

func (s *Session) closeStreams() error {
	var result error
	for name, stream := range s.streams {
		result = errors.Join(result, stream.file.Close(), os.Remove(stream.file.Name()))
		delete(s.streams, name)
	}
	return result
}
