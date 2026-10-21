package postgres

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/migrations"
	"github.com/stretchr/testify/require"
)

func TestOversizedSemanticBodyRemainsDownloadable(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := New(pool)
	store, err := artifact.New(t.TempDir())
	require.NoError(t, err)
	content := strings.Repeat("x", 16777217)
	ref, err := store.Put(ctx, "job", "application/octet-stream", strings.NewReader(content))
	require.NoError(t, err)
	record := source("oversized")
	record.Source = "codex"
	record.Format = "codex.exec.jsonl"
	record.FormatVersion = "0.162.1"
	record.Body = history.Body{Artifact: &ref, Size: 16777217}
	require.NoError(t, repo.Ingest(ctx, []history.Record{record}))
	processor := history.NewProcessor(repo, store, map[string]history.Transformer{"codex": history.CodexTransformer{}})
	worked, err := processor.ProcessNext(ctx)
	require.NoError(t, err)
	require.True(t, worked)
	detail, err := repo.Record(ctx, "job", "oversized")
	require.NoError(t, err)
	require.Equal(t, "unsupported", detail.Processing.Status)
	require.Equal(t, &ref, detail.Record.Body.Artifact)
	reader, err := store.Open(ctx, "job", ref)
	require.NoError(t, err)
	defer reader.Close()
	size, err := io.Copy(io.Discard, reader)
	require.NoError(t, err)
	require.Equal(t, int64(16777217), size)
}

func TestLargeNormalizedPayloadReferencesUnchangedOriginal(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := New(pool)
	payload, err := json.Marshal(map[string]any{"type": "item.completed", "item": map[string]string{"id": "message", "type": "agent_message", "text": strings.Repeat("message ", 16000)}})
	require.NoError(t, err)
	record := source("large")
	record.Source = "codex"
	record.Format = "codex.exec.jsonl"
	record.FormatVersion = "0.162.1"
	record.Body = history.InlineBody(payload)
	require.NoError(t, repo.Ingest(ctx, []history.Record{record}))
	processor := history.NewProcessor(repo, nil, map[string]history.Transformer{"codex": history.CodexTransformer{}})
	_, err = processor.ProcessNext(ctx)
	require.NoError(t, err)
	page, err := repo.Events(ctx, history.Filter{JobID: "job", Limit: 100})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.JSONEq(t, `{"source_record_id":"large"}`, string(page.Items[0].Payload))
	detail, err := repo.Record(ctx, "job", "large")
	require.NoError(t, err)
	require.Equal(t, payload, *detail.Record.Body.Inline)
}

func TestProcessorRetainsUnknownAndMalformedOriginals(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := New(pool)
	processor := history.NewProcessor(repo, nil, map[string]history.Transformer{"codex": history.CodexTransformer{}})
	for i, tc := range []struct{ id, body, state string }{{"unknown", `{"type":"future.event"}`, "unsupported"}, {"malformed", `{"type":`, "failed"}} {
		record := source(tc.id)
		record.Source = "codex"
		record.Format = "codex.exec.jsonl"
		record.FormatVersion = "0.162.1"
		record.Sequence = int64(i + 1)
		record.Body = history.InlineBody([]byte(tc.body))
		require.NoError(t, repo.Ingest(ctx, []history.Record{record}))
		worked, err := processor.ProcessNext(ctx)
		require.NoError(t, err)
		require.True(t, worked)
		stored, err := repo.Record(ctx, "job", tc.id)
		require.NoError(t, err)
		require.Equal(t, tc.state, stored.Processing.Status)
		require.Equal(t, tc.body, string(*stored.Record.Body.Inline))
	}
}

func TestMalformedWorkerMetadataIsFailedRatherThanRetriedForever(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := New(pool)
	record := source("malformed-worker")
	record.SessionID = "session"
	record.Format = "session.started"
	record.Body = history.InlineBody([]byte(`{"model":false}`))
	require.NoError(t, repo.Ingest(ctx, []history.Record{record}))
	processor := history.NewProcessor(repo, nil, map[string]history.Transformer{"worker": history.WorkerTransformer{}})
	worked, err := processor.ProcessNext(ctx)
	require.NoError(t, err)
	require.True(t, worked)
	stored, err := repo.Record(ctx, "job", "malformed-worker")
	require.NoError(t, err)
	require.Equal(t, "failed", stored.Processing.Status)
	worked, err = processor.ProcessNext(ctx)
	require.NoError(t, err)
	require.False(t, worked)
}

func TestProcessorRebuildsSessionInSourceOrderDuringReprocessing(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := New(pool)
	processor := history.NewProcessor(repo, nil, map[string]history.Transformer{"worker": history.WorkerTransformer{}, "codex": history.CodexTransformer{}})
	inputs := []struct{ id, format, body string }{
		{"started", "session.started", `{"model":{"backend":"codex","cli_version":"0.162.1","selection_policy":"default"}}`},
		{"usage", "codex.exec.jsonl", `{"type":"turn.completed","usage":{"input_tokens":100,"cached_input_tokens":40,"output_tokens":20}}`},
		{"accepted", "response.accepted", `{"accepted":true}`},
		{"finished", "session.finished", `{"capture_complete":true}`},
	}
	for i, input := range inputs {
		record := source(input.id)
		record.SessionID = "session"
		record.Sequence = int64(i + 1)
		record.Format = input.format
		record.Body = history.InlineBody([]byte(input.body))
		if i == 1 {
			record.Source = "codex"
			record.FormatVersion = "0.162.1"
		}
		require.NoError(t, repo.Ingest(ctx, []history.Record{record}))
		worked, err := processor.ProcessNext(ctx)
		require.NoError(t, err)
		require.True(t, worked)
	}
	before, err := repo.History(ctx, "job")
	require.NoError(t, err)
	require.Len(t, before.Sessions, 1)
	require.Equal(t, "accepted", before.Sessions[0].State)
	require.True(t, before.Sessions[0].CaptureComplete)
	require.Equal(t, int64(100), *before.Sessions[0].Usage.InputTokens)
	require.NoError(t, repo.Reprocess(ctx, "started"))
	_, err = processor.ProcessNext(ctx)
	require.NoError(t, err)
	require.NoError(t, repo.Reprocess(ctx, "usage"))
	_, err = processor.ProcessNext(ctx)
	require.NoError(t, err)
	after, err := repo.History(ctx, "job")
	require.NoError(t, err)
	require.Equal(t, before.Sessions, after.Sessions)
	page, err := repo.Events(ctx, history.Filter{JobID: "job", Limit: 100})
	require.NoError(t, err)
	require.Len(t, page.Items, 5)
	var usage struct {
		Scope string        `json:"scope"`
		Usage history.Usage `json:"usage"`
	}
	for _, event := range page.Items {
		if event.Type == "usage.reported" {
			require.NoError(t, json.Unmarshal(event.Payload, &usage))
		}
	}
	require.Equal(t, int64(100), *usage.Usage.InputTokens)
}
