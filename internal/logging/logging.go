// Package logging enriches context-aware slog records with lifecycle metadata.
package logging

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"sync"
)

// Correlation field names are shared by HTTP and activity logging.
const (
	RequestID           = "request_id"
	TemporalExecutionID = "temporal_execution_id"
	AttemptID           = "attempt_id"
	SessionID           = "session_id"
	ExecutionID         = "execution_id"
	Workflow            = "workflow"
	StepID              = "step_id"
	Visit               = "visit"
	WorkerID            = "worker_id"
	WorkerRevision      = "worker_revision"
	WorkflowDigest      = "workflow_digest"
	ActivityID          = "activity_id"
	ActivityType        = "activity_type"
	Attempt             = "attempt"
	TemporalRunID       = "temporal_run_id"
	DurationMS          = "duration_ms"
)

type scopeKey struct{}

// A scope is shared by contexts within one lifecycle so metadata learned later
// also reaches its completion log. NewContext isolates a nested lifecycle.
type scope struct {
	mu    sync.RWMutex
	attrs []slog.Attr
}

// Configure sets the process logger at its executable composition root.
func Configure(output io.Writer, service string) {
	slog.SetDefault(slog.New(NewHandler(slog.NewJSONHandler(output, nil))).With("service", service))
}

// NewContext starts an isolated scope, inheriting a snapshot of parent fields.
func NewContext(ctx context.Context, attrs ...slog.Attr) context.Context {
	s := &scope{}
	if parent, ok := ctx.Value(scopeKey{}).(*scope); ok {
		s.attrs = parent.snapshot()
	}
	ctx = context.WithValue(ctx, scopeKey{}, s)
	return Enrich(ctx, attrs...)
}

// Enrich adds or replaces fields in the current lifecycle. If no scope exists,
// it returns a new scoped context; callers must pass that context downstream.
func Enrich(ctx context.Context, attrs ...slog.Attr) context.Context {
	s, ok := ctx.Value(scopeKey{}).(*scope)
	if !ok {
		return NewContext(ctx, attrs...)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, attr := range attrs {
		index := slices.IndexFunc(s.attrs, func(existing slog.Attr) bool { return existing.Key == attr.Key })
		if index < 0 {
			s.attrs = append(s.attrs, attr)
		} else {
			s.attrs[index] = attr
		}
	}
	return ctx
}

func (s *scope) snapshot() []slog.Attr {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.attrs)
}

type contextHandler struct{ next slog.Handler }

// NewHandler retains ordinary slog behavior while enriching context-aware calls.
func NewHandler(next slog.Handler) slog.Handler { return &contextHandler{next: next} }

// Enabled delegates level filtering to the underlying handler.
func (h *contextHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

// Handle adds context correlation attributes before forwarding the log record.
func (h *contextHandler) Handle(ctx context.Context, record slog.Record) error {
	if s, ok := ctx.Value(scopeKey{}).(*scope); ok {
		record = record.Clone()
		record.AddAttrs(s.snapshot()...)
	}
	return h.next.Handle(ctx, record)
}

// WithAttrs preserves context enrichment while adding fixed attributes.
func (h *contextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &contextHandler{next: h.next.WithAttrs(attrs)}
}

// WithGroup preserves context enrichment within the requested attribute group.
func (h *contextHandler) WithGroup(name string) slog.Handler {
	return &contextHandler{next: h.next.WithGroup(name)}
}
