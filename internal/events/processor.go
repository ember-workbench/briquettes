package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/ember-workbench/briquettes/internal/logging"
)

const processingDiagnosticLimit = 4096

// Transformer interprets one provider format while retaining its immutable source.
type Transformer interface {
	Version() int
	Transform(context.Context, Record, []byte) (TransformResult, error)
}

// ProcessingRepository provides originals and atomic publication of their interpretation results.
type ProcessingRepository interface {
	Pending(ctx context.Context) (SourceDetail, error)
	Publish(ctx context.Context, recordID string, expectedGeneration, version int, status, diagnostic string, result TransformResult) error
	SessionEvents(ctx context.Context, sessionID, excludeID string, consume func(int64, Event) error) error
}

// Processor interprets pending originals through registered format transformers.
type Processor struct {
	repository ProcessingRepository
	bodies     BodyStore
	transforms map[string]Transformer
}

// NewProcessor constructs a processor using caller-owned persistence and body storage.
func NewProcessor(repository ProcessingRepository, bodies BodyStore, transforms map[string]Transformer) *Processor {
	owned := make(map[string]Transformer, len(transforms))
	for source, transformer := range transforms {
		owned[source] = transformer
	}
	return &Processor{repository: repository, bodies: bodies, transforms: owned}
}

// ProcessNext publishes interpretation and projections atomically. Provider parse
// failures become diagnostics; I/O failures leave the original pending for retry.
func (p *Processor) ProcessNext(ctx context.Context) (bool, error) {
	detail, err := p.repository.Pending(ctx)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	record := detail.Record
	ctx = logging.NewContext(ctx, slog.String(logging.ExecutionID, record.ExecutionID), slog.String("source_record_id", record.ID))
	result := TransformResult{}
	version := 0
	transformer, known := p.transforms[record.Source]
	var processingErr error
	if !known {
		processingErr = ErrUnsupported
	} else {
		version = transformer.Version()
		body, err := ReadBody(ctx, p.bodies, record)
		if err == nil {
			result, processingErr = transformer.Transform(ctx, record, body)
		} else {
			processingErr = err
		}
	}
	if err := ctx.Err(); err != nil {
		return true, err
	}
	if processingErr != nil && !errors.Is(processingErr, ErrInvalid) && !errors.Is(processingErr, ErrUnsupported) {
		return true, processingErr
	}
	if processingErr == nil {
		if err := p.reduceSession(ctx, record, &result, detail.Processing.Generation > 0); err != nil {
			if !errors.Is(err, ErrInvalid) {
				return true, err
			}
			processingErr = err
		}
		for i := range result.Events {
			if !json.Valid(result.Events[i].Payload) {
				processingErr = fmt.Errorf("%w: transformer returned non-JSON payload", ErrInvalid)
				break
			}
			if len(result.Events[i].Payload) > EventPayloadLimit {
				reference, err := json.Marshal(struct {
					SourceRecordID string `json:"source_record_id"`
				}{record.ID})
				if err != nil {
					return true, err
				}
				result.Events[i].Payload = reference
			}
		}
	}
	status := ProcessingProcessed
	diagnostic := ""
	if processingErr != nil {
		status = ProcessingFailed
		if errors.Is(processingErr, ErrUnsupported) {
			status = ProcessingUnsupported
		}
		diagnostic = processingErr.Error()
		if len(diagnostic) > processingDiagnosticLimit {
			diagnostic = diagnostic[:processingDiagnosticLimit]
		}
		result = TransformResult{}
	}
	err = p.repository.Publish(ctx, record.ID, detail.Processing.Generation, version, status, diagnostic, result)
	if err != nil {
		return true, fmt.Errorf("publish processed source record: %w", err)
	}
	return true, nil
}

func (p *Processor) reduceSession(ctx context.Context, record Record, result *TransformResult, reprocessing bool) error {
	if record.SessionID == "" {
		return nil
	}
	// A replacement can remove the previous summary events entirely. Rebuild
	// all reprocessed session records, even when the new result is empty.
	affectsSummary := reprocessing
	for _, event := range result.Events {
		switch event.Type {
		case SessionStarted, ProcessExited, ResponseAccepted, SessionFinished, CaptureDegraded, UsageReported:
			affectsSummary = true
		}
	}
	if !affectsSummary {
		return nil
	}
	reducer := NewSessionReducer(record.Correlation)
	candidateApplied := false
	applyCandidate := func() error {
		for _, event := range result.Events {
			if err := reducer.Apply(event); err != nil {
				return fmt.Errorf("%w: invalid session projection: %v", ErrInvalid, err)
			}
		}
		candidateApplied = true
		return nil
	}
	err := p.repository.SessionEvents(ctx, record.SessionID, record.ID, func(sequence int64, event Event) error {
		if !candidateApplied && sequence > record.Sequence {
			if err := applyCandidate(); err != nil {
				return err
			}
		}
		if err := reducer.Apply(event); err != nil {
			return fmt.Errorf("%w: invalid session projection: %v", ErrInvalid, err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if !candidateApplied {
		if err := applyCandidate(); err != nil {
			return err
		}
	}
	summary := reducer.Session()
	result.Projection.Session = &summary
	return nil
}

// Run is owned by the API lifecycle. All waits and repository calls use ctx.
func (p *Processor) Run(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}
		worked, err := p.ProcessNext(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			slog.ErrorContext(ctx, "history processing failed", "error", err)
		}
		if worked && err == nil {
			continue
		}
		timer := time.NewTimer(ProcessingPoll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
}
