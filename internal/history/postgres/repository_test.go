package postgres

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/migrations"
	"github.com/stretchr/testify/require"
)

func testDatabase(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()
	address := postgresAddress(t)
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, address)
	require.NoError(t, err)
	var nonce [12]byte
	_, err = rand.Read(nonce[:])
	require.NoError(t, err)
	schema := "test_" + hex.EncodeToString(nonce[:])
	_, err = admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize())
	require.NoError(t, err)
	u, err := url.Parse(address)
	require.NoError(t, err)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	pool, err := pgxpool.New(ctx, u.String())
	require.NoError(t, err)
	t.Cleanup(func() {
		pool.Close()
		cleanupCtx, cancel := context.WithTimeout(context.Background(), testSchemaCleanupTimeout)
		defer cancel()
		_, err := admin.Exec(cleanupCtx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		if err != nil {
			t.Error(err)
		}
		admin.Close()
	})
	return pool, u.String()
}

func source(id string) history.Record {
	return history.Record{EnvelopeVersion: 1, ID: id, Correlation: history.Correlation{JobID: "job"}, Source: "worker", Format: "output.chunk", FormatVersion: "1", CapturedAt: time.Date(2026, 10, 20, 12, 0, 0, 123, time.UTC), Sequence: 1, Body: history.InlineBody([]byte{0xff, 0, 10, 0x80})}
}

func TestInitialMigrationsPreserveExistingEvidence(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.Error(t, migrations.CheckSchema(ctx, pool))
	require.NoError(t, migrations.Run(ctx, dsn, 1))
	repo := New(pool)
	record := source("first")
	record.ExecutionID = history.ExecutionID("namespace", "job", "run")
	record.Provider = &history.ProviderReference{Namespace: "namespace", WorkflowID: "job", RunID: "run"}
	require.NoError(t, repo.Ingest(ctx, []history.Record{record}))
	require.NoError(t, repo.Publish(ctx, "first", 0, 1, "processed", "", history.TransformResult{Events: []history.Event{{Type: "example", Payload: json.RawMessage(`{"preserved":true}`)}}}))
	_, err := pool.Exec(ctx, `INSERT INTO collector_executions(execution_id,job_id,namespace,run_id,last_event_id) VALUES(@execution_id,@job_id,@namespace,@run_id,@last_event_id)`, pgx.StrictNamedArgs{"execution_id": record.ExecutionID, "job_id": "job", "namespace": "namespace", "run_id": "run", "last_event_id": 17})
	require.NoError(t, err)
	require.NoError(t, migrations.Run(ctx, dsn, 2))
	require.Error(t, migrations.CheckSchema(ctx, pool), "version 3 predates the explicit history reset")
	before, err := repo.Record(ctx, "job", "first")
	require.NoError(t, err)
	require.Equal(t, []byte{0xff, 0, 10, 0x80}, *before.Record.Body.Inline)
	require.Equal(t, "processed", before.Processing.Status)
	require.NoError(t, migrations.Run(ctx, dsn, -1))
	require.Error(t, migrations.CheckSchema(ctx, pool))
	require.NoError(t, migrations.Run(ctx, dsn, 1))
	after, err := repo.Record(ctx, "job", "first")
	require.NoError(t, err)
	require.Equal(t, before, after)
	page, err := repo.Events(ctx, history.Filter{JobID: "job", IncludeRaw: true, Limit: 100})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	var checkpoint int64
	require.NoError(t, pool.QueryRow(ctx, "SELECT last_event_id FROM collector_executions").Scan(&checkpoint))
	require.Equal(t, int64(17), checkpoint)
}

func TestReprocessingSelectsOneGeneration(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := New(pool)
	require.NoError(t, repo.Ingest(ctx, []history.Record{source("record")}))
	require.NoError(t, repo.Publish(ctx, "record", 0, 1, "processed", "", history.TransformResult{Events: []history.Event{{Type: "usage", Payload: json.RawMessage(`{"input_tokens":10}`)}}}))
	require.NoError(t, repo.Reprocess(ctx, "record"))
	require.NoError(t, repo.Publish(ctx, "record", 1, 2, "processed", "", history.TransformResult{Events: []history.Event{{Type: "usage", Payload: json.RawMessage(`{"input_tokens":20}`)}}}))
	page, err := repo.Events(ctx, history.Filter{JobID: "job", Limit: 100})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.JSONEq(t, `{"input_tokens":20}`, string(page.Items[0].Payload))
	require.NoError(t, repo.Publish(ctx, "record", 2, 3, "failed", "bad parser", history.TransformResult{}))
	retained, err := repo.Events(ctx, history.Filter{JobID: "job", Limit: 100})
	require.NoError(t, err)
	require.Equal(t, page.Items, retained.Items)
	detail, err := repo.Record(ctx, "job", "record")
	require.NoError(t, err)
	require.Equal(t, "failed", detail.Processing.Status)
	require.Equal(t, "bad parser", detail.Processing.Diagnostic)
}

func TestDirtySchemaIsRejected(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	_, err := pool.Exec(ctx, "UPDATE schema_migrations SET dirty=true")
	require.NoError(t, err)
	require.ErrorContains(t, migrations.CheckSchema(ctx, pool), "dirty true")
	require.Error(t, migrations.Run(ctx, dsn, 0))
}

func TestIngestIsAtomicIdempotentAndPreservesBytes(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := New(pool)
	original := source("original")
	require.NoError(t, repo.Ingest(ctx, []history.Record{original}))
	require.NoError(t, repo.Ingest(ctx, []history.Record{original, original}))
	altered := original
	altered.Body = history.InlineBody([]byte("changed"))
	require.ErrorIs(t, repo.Ingest(ctx, []history.Record{source("rollback"), altered}), history.ErrConflict)
	_, err := repo.Record(ctx, "job", "rollback")
	require.ErrorIs(t, err, history.ErrNotFound)
	stored, err := repo.Record(ctx, "job", "original")
	require.NoError(t, err)
	require.Equal(t, original, stored.Record)
	_, err = repo.Record(ctx, "other", "original")
	require.ErrorIs(t, err, history.ErrNotFound)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	require.ErrorIs(t, repo.Ingest(canceled, []history.Record{source("canceled")}), context.Canceled)
}

func TestPublicationSerializesCommitOrder(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := New(pool)
	require.NoError(t, repo.Ingest(ctx, []history.Record{source("one"), source("two")}))
	first, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer first.Rollback(ctx)
	var value int64
	require.NoError(t, first.QueryRow(ctx, "UPDATE history_publication SET value=value+1 WHERE singleton RETURNING value").Scan(&value))
	started, done := make(chan struct{}), make(chan error, 1)
	go func() {
		close(started)
		done <- repo.Publish(ctx, "two", 0, 1, "processed", "", history.TransformResult{Events: []history.Event{{Type: "output", Payload: json.RawMessage(`{"text":"two"}`)}}})
	}()
	<-started
	select {
	case err := <-done:
		t.Fatalf("publication bypassed locked earlier commit: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	require.NoError(t, first.Commit(ctx))
	require.NoError(t, <-done)
	page, err := repo.Events(ctx, history.Filter{JobID: "job", IncludeRaw: true, Limit: 100})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Equal(t, "two", page.Items[0].SourceRecordID)
	require.NotEqual(t, "0", page.NextCursor)
	empty, err := repo.Events(ctx, history.Filter{JobID: "job", IncludeRaw: true, After: parseCursor(t, page.NextCursor), Limit: 100})
	require.NoError(t, err)
	require.Empty(t, empty.Items)
}

func parseCursor(t *testing.T, s string) int64 {
	t.Helper()
	var n int64
	require.NoError(t, json.Unmarshal([]byte(s), &n))
	return n
}
