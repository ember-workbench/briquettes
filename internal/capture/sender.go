package capture

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/factoryclient"
)

const (
	// SenderFlushInterval sets the normal delay between outbox delivery checks.
	SenderFlushInterval = 250 * time.Millisecond
	// SenderRetryMinimum sets the initial backoff after unsuccessful outbox delivery.
	SenderRetryMinimum = time.Second
	// SenderRetryMaximum caps backoff after repeated outbox delivery failures.
	SenderRetryMaximum = 30 * time.Second
)

// DeliveryClient publishes original records and returns their acknowledged identities.
type DeliveryClient interface {
	Put(context.Context, string, string, io.Reader) (artifact.Ref, error)
	Ingest(context.Context, []events.Record) ([]string, error)
}

// Sender delivers pending outbox records with bounded retry backoff.
type Sender struct {
	outbox *Outbox
	client DeliveryClient
}

// NewSender binds a caller-owned outbox and publication client.
func NewSender(outbox *Outbox, client DeliveryClient) (*Sender, error) {
	if outbox == nil || client == nil {
		return nil, fmt.Errorf("sender requires outbox and delivery client")
	}
	return &Sender{outbox: outbox, client: client}, nil
}

// Deliver attempts one bounded batch. Only an exact committed receipt permits
// deletion. Permanent source rejection is isolated; deployment/auth failures retry.
func (s *Sender) Deliver(ctx context.Context) error {
	records, err := s.outbox.Pending(ctx, events.BatchRecordLimit, int(events.BatchBodyLimit))
	if err != nil || len(records) == 0 {
		return err
	}
	return s.deliver(ctx, records)
}

func (s *Sender) deliver(ctx context.Context, records []events.Record) error {
	for _, record := range records {
		reader, staged, err := s.outbox.OpenBody(ctx, record.ID)
		if err != nil {
			return fmt.Errorf("open queued content: %w", err)
		}
		if !staged {
			continue
		}
		ref, uploadErr := s.client.Put(ctx, record.ExecutionID, record.Body.Artifact.MediaType, reader)
		err = errors.Join(uploadErr, reader.Close())
		if err != nil {
			return fmt.Errorf("upload queued content: %w", err)
		}
		if ref != *record.Body.Artifact {
			return fmt.Errorf("%w: queued upload reference mismatch", artifact.ErrIntegrity)
		}
	}
	ids, err := s.client.Ingest(ctx, records)
	if err == nil {
		if len(ids) != len(records) {
			return fmt.Errorf("history receipt does not acknowledge the complete batch")
		}
		expected := make(map[string]struct{}, len(records))
		for _, record := range records {
			expected[record.ID] = struct{}{}
		}
		for _, id := range ids {
			if _, ok := expected[id]; !ok {
				return fmt.Errorf("history receipt contains unexpected or duplicate identity")
			}
			delete(expected, id)
		}
		return s.outbox.Ack(ctx, ids)
	}
	var responseError *factoryclient.ResponseError
	if !errors.As(err, &responseError) {
		return err
	}
	status := responseError.StatusCode
	if status == http.StatusBadRequest || status == http.StatusConflict || status == http.StatusRequestEntityTooLarge || status == http.StatusUnprocessableEntity {
		if len(records) == 1 {
			slog.ErrorContext(ctx, "history record quarantined", "record_id", records[0].ID, "execution_id", records[0].ExecutionID, "http_status", status)
			return s.outbox.Quarantine(ctx, records[0].ID)
		}
		middle := len(records) / 2
		if err := s.deliver(ctx, records[:middle]); err != nil {
			return err
		}
		return s.deliver(ctx, records[middle:])
	}
	return fmt.Errorf("history ingestion returned HTTP %d", status)
}

// Run delivers pending originals until cancellation, retaining unacknowledged records for retry.
func (s *Sender) Run(ctx context.Context) error {
	delay := time.Duration(0)
	retry := SenderRetryMinimum
	for {
		if err := wait(ctx, delay); err != nil {
			return err
		}
		if err := s.Deliver(ctx); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			slog.WarnContext(ctx, "history delivery deferred", "error", err)
			delay = retry
			retry = min(retry*2, SenderRetryMaximum)
		} else {
			delay = SenderFlushInterval
			retry = SenderRetryMinimum
		}
	}
}

func wait(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}
