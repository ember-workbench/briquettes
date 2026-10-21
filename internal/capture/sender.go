package capture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/history/transport"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

const (
	SenderFlushInterval  = 250 * time.Millisecond
	SenderRequestTimeout = 10 * time.Second
	SenderRetryMinimum   = time.Second
	SenderRetryMaximum   = 30 * time.Second
	receiptBodyLimit     = 64 << 10
)

type Sender struct {
	outbox *Outbox
	client *wire.Client
}

func NewSender(outbox *Outbox, baseURL, token string) (*Sender, error) {
	u, err := url.Parse(baseURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("history ingestion URL must be an absolute HTTP(S) base URL without credentials, query or fragment")
	}
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n\t ") {
		return nil, fmt.Errorf("history ingestion token must be nonempty without whitespace")
	}
	client, err := wire.NewClient(baseURL, wire.WithHTTPClient(&http.Client{Timeout: SenderRequestTimeout, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}), wire.WithRequestEditorFn(func(ctx context.Context, r *http.Request) error {
		r.Header.Set(transport.AuthorizationHeader, transport.AuthorizationScheme+" "+token)
		return nil
	}))
	if err != nil {
		return nil, err
	}
	return &Sender{outbox: outbox, client: client}, nil
}

// Deliver attempts one bounded batch. Only an exact committed receipt permits
// deletion. Permanent source rejection is isolated; deployment/auth failures retry.
func (s *Sender) Deliver(ctx context.Context) error {
	records, err := s.outbox.Pending(ctx, history.BatchRecordLimit, int(history.BatchBodyLimit))
	if err != nil || len(records) == 0 {
		return err
	}
	return s.deliver(ctx, records)
}

func (s *Sender) deliver(ctx context.Context, records []history.Record) error {
	batch := wire.RecordBatch{Records: make([]wire.SourceRecord, len(records))}
	for i, record := range records {
		batch.Records[i] = transport.ToRecord(record)
	}
	response, err := s.client.IngestHistoryRecords(ctx, batch)
	if err != nil {
		return fmt.Errorf("deliver history batch: %w", err)
	}
	if response.StatusCode == http.StatusOK {
		data, readErr := io.ReadAll(io.LimitReader(response.Body, receiptBodyLimit+1))
		err := errors.Join(readErr, response.Body.Close())
		if err != nil {
			return err
		}
		if len(data) > receiptBodyLimit {
			return fmt.Errorf("history receipt exceeds size limit")
		}
		var receipt wire.IngestionReceipt
		if err := json.Unmarshal(data, &receipt); err != nil {
			return fmt.Errorf("decode history receipt: %w", err)
		}
		if len(receipt.RecordIds) != len(records) {
			return fmt.Errorf("history receipt does not acknowledge the complete batch")
		}
		expected := make(map[string]struct{}, len(records))
		for _, record := range records {
			expected[record.ID] = struct{}{}
		}
		for _, id := range receipt.RecordIds {
			if _, ok := expected[id]; !ok {
				return fmt.Errorf("history receipt contains unexpected or duplicate identity")
			}
			delete(expected, id)
		}
		return s.outbox.Ack(ctx, receipt.RecordIds)
	}
	status := response.StatusCode
	if err := response.Body.Close(); err != nil {
		return fmt.Errorf("close history receipt: %w", err)
	}
	if status == http.StatusBadRequest || status == http.StatusConflict || status == http.StatusRequestEntityTooLarge || status == http.StatusUnprocessableEntity {
		if len(records) == 1 {
			slog.ErrorContext(ctx, "history record quarantined", "record_id", records[0].ID, "job_id", records[0].JobID, "http_status", status)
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
