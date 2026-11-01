package repositories

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/api/database/migrations"
	"github.com/ember-workbench/briquettes/internal/events"
)

func source(id string) events.Record {
	return events.Record{EnvelopeVersion: 2, ID: id, ExecutionID: "job", Source: "worker", Format: "output.chunk", FormatVersion: "1", CapturedAt: time.Date(2026, 10, 20, 12, 0, 0, 123, time.UTC), Sequence: 1, Body: events.InlineBody([]byte{0xff, 0, 10, 0x80})}
}

func TestReprocessingSelectsOneGeneration(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := testRepository(t, pool)
	require.NoError(t, repo.Ingest(ctx, []events.Record{source("record")}))
	require.NoError(t, repo.Publish(ctx, "record", 0, 1, "processed", "", events.TransformResult{Events: []events.Event{{Type: "usage", Payload: json.RawMessage(`{"input_tokens":10}`)}}}))
	require.NoError(t, repo.Reprocess(ctx, "record"))
	require.NoError(t, repo.Publish(ctx, "record", 1, 2, "processed", "", events.TransformResult{Events: []events.Event{{Type: "usage", Payload: json.RawMessage(`{"input_tokens":20}`)}}}))
	page, err := repo.Events(ctx, events.Filter{ExecutionID: "job", Limit: 100})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.JSONEq(t, `{"input_tokens":20}`, string(page.Items[0].Payload))
	require.NoError(t, repo.Publish(ctx, "record", 2, 3, "failed", "bad parser", events.TransformResult{}))
	retained, err := repo.Events(ctx, events.Filter{ExecutionID: "job", Limit: 100})
	require.NoError(t, err)
	require.Equal(t, page.Items, retained.Items)
	detail, err := repo.Record(ctx, "job", "record")
	require.NoError(t, err)
	require.Equal(t, "failed", detail.Processing.Status)
	require.Equal(t, "bad parser", detail.Processing.Diagnostic)
}

func TestIngestIsAtomicIdempotentAndPreservesBytes(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := testRepository(t, pool)
	original := source("original")
	require.NoError(t, repo.Ingest(ctx, []events.Record{original}))
	require.NoError(t, repo.Ingest(ctx, []events.Record{original, original}))
	altered := original
	altered.Body = events.InlineBody([]byte("changed"))
	require.ErrorIs(t, repo.Ingest(ctx, []events.Record{source("rollback"), altered}), events.ErrConflict)
	_, err := repo.Record(ctx, "job", "rollback")
	require.ErrorIs(t, err, events.ErrNotFound)
	stored, err := repo.Record(ctx, "job", "original")
	require.NoError(t, err)
	require.Equal(t, original, stored.Record)
	_, err = repo.Record(ctx, "other", "original")
	require.ErrorIs(t, err, events.ErrNotFound)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	require.ErrorIs(t, repo.Ingest(canceled, []events.Record{source("canceled")}), context.Canceled)
}

func TestPublicationSerializesCommitOrder(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := testRepository(t, pool)
	require.NoError(t, repo.Ingest(ctx, []events.Record{source("one"), source("two")}))
	first, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer func() {
		// Rollback is best-effort after commit or an earlier operation failure.
		_ = first.Rollback(ctx)
	}()
	var value int64
	require.NoError(t, first.QueryRow(ctx, "UPDATE event_publication SET value=value+1 WHERE singleton RETURNING value").Scan(&value))
	started, done := make(chan struct{}), make(chan error, 1)
	go func() {
		close(started)
		done <- repo.Publish(ctx, "two", 0, 1, "processed", "", events.TransformResult{Events: []events.Event{{Type: "output", Payload: json.RawMessage(`{"text":"two"}`)}}})
	}()
	<-started
	select {
	case err := <-done:
		t.Fatalf("publication bypassed locked earlier commit: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	require.NoError(t, first.Commit(ctx))
	require.NoError(t, <-done)
	page, err := repo.Events(ctx, events.Filter{ExecutionID: "job", IncludeRaw: true, Limit: 100})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Equal(t, "two", page.Items[0].SourceRecordID)
	require.NotEqual(t, "0", page.NextCursor)
	empty, err := repo.Events(ctx, events.Filter{ExecutionID: "job", IncludeRaw: true, After: parseCursor(t, page.NextCursor), Limit: 100})
	require.NoError(t, err)
	require.Empty(t, empty.Items)
}

func parseCursor(t *testing.T, s string) int64 {
	t.Helper()
	var n int64
	require.NoError(t, json.Unmarshal([]byte(s), &n))
	return n
}
