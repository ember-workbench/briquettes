package postgres

import (
	"context"
	"encoding/json"
	"fmt"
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
	repo := testRepository(t, pool)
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
	repo := testRepository(t, pool)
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
	page, err := repo.Events(ctx, history.Filter{RunID: "job", Limit: 100})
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
	repo := testRepository(t, pool)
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
	repo := testRepository(t, pool)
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
	repo := testRepository(t, pool)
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
	page, err := repo.Events(ctx, history.Filter{RunID: "job", Limit: 100})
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

type replacementTransformer struct{ events []history.Event }

func (replacementTransformer) Version() int { return 2 }
func (t replacementTransformer) Transform(context.Context, history.Record, []byte) (history.TransformResult, error) {
	return history.TransformResult{Events: t.events}, nil
}

func TestReprocessingRemovesUsageFromSessionSummary(t *testing.T) {
	for _, empty := range []bool{false, true} {
		t.Run(map[bool]string{false: "non-summary replacement", true: "empty replacement"}[empty], func(t *testing.T) {
			pool, dsn := testDatabase(t)
			ctx := context.Background()
			require.NoError(t, migrations.Run(ctx, dsn, 0))
			repo := testRepository(t, pool)
			started := source("started")
			started.SessionID = "session"
			started.Format = "session.started"
			started.Body = history.InlineBody([]byte(`{"model":{"backend":"codex","selection_policy":"default"}}`))
			usage := started
			usage.ID, usage.Sequence, usage.Source = "usage", 2, "codex"
			usage.Format, usage.FormatVersion = "codex.exec.jsonl", "0.162.1"
			usage.Body = history.InlineBody([]byte(`{"type":"turn.completed","usage":{"input_tokens":100,"output_tokens":20}}`))
			require.NoError(t, repo.Ingest(ctx, []history.Record{started, usage}))
			processor := history.NewProcessor(repo, nil, map[string]history.Transformer{"worker": history.WorkerTransformer{}, "codex": history.CodexTransformer{}})
			for range 2 {
				worked, err := processor.ProcessNext(ctx)
				require.NoError(t, err)
				require.True(t, worked)
			}
			before, err := repo.History(ctx, "job")
			require.NoError(t, err)
			require.Equal(t, int64(100), *before.Sessions[0].Usage.InputTokens)
			replacement := replacementTransformer{events: []history.Event{{Type: "turn.completed", Payload: []byte(`{}`)}}}
			if empty {
				replacement.events = nil
			}
			processor = history.NewProcessor(repo, nil, map[string]history.Transformer{"codex": replacement})
			require.NoError(t, repo.Reprocess(ctx, "usage"))
			worked, err := processor.ProcessNext(ctx)
			require.NoError(t, err)
			require.True(t, worked)
			after, err := repo.History(ctx, "job")
			require.NoError(t, err)
			require.False(t, after.Sessions[0].Usage.Known)
			require.Nil(t, after.Sessions[0].Usage.InputTokens)
			page, err := repo.Events(ctx, history.Filter{RunID: "job", Type: "usage.reported", Limit: 100})
			require.NoError(t, err)
			require.Empty(t, page.Items)
		})
	}
}

func TestWorkerObservedRetriesReconcileWithFinalSchedulerAttempt(t *testing.T) {
	for _, schedulerFirst := range []bool{false, true} {
		t.Run(map[bool]string{false: "worker first", true: "scheduler first"}[schedulerFirst], func(t *testing.T) {
			pool, dsn := testDatabase(t)
			ctx := context.Background()
			require.NoError(t, migrations.Run(ctx, dsn, 0))
			repo := testRepository(t, pool)
			executionID := history.ExecutionID("ns", "job", "run")
			scheduler := source("scheduler-final")
			scheduler.ExecutionID = executionID
			scheduler.Sequence = 10
			require.NoError(t, repo.Ingest(ctx, []history.Record{scheduler}))
			finalAttemptID := history.AttemptID("ns", "job", "run", "activity", 2)
			completed := history.TransformResult{Projection: history.Projection{
				Attempt: &history.Attempt{ID: finalAttemptID, ExecutionID: executionID, StepID: "step", Visit: 1, WorkerID: "coder", ActivityID: "activity", ActivityType: "ImplementV1", Attempt: 2, State: "completed", Details: []byte(`{"result":"accepted"}`)},
				Order:   &history.ProjectionOrder{Sequence: 10},
			}}
			if schedulerFirst {
				require.NoError(t, repo.Publish(ctx, scheduler.ID, 0, 1, "processed", "", completed))
			}
			// No scheduler lifecycle for attempt 1 exists. Only worker capture
			// identifies it, and a failed process is not activity completion.
			for attempt := 1; attempt <= 2; attempt++ {
				record := source(fmt.Sprintf("worker-%d", attempt))
				record.ExecutionID = executionID
				record.AttemptID = history.AttemptID("ns", "job", "run", "activity", attempt)
				record.StepID, record.Visit, record.WorkerID = "step", 1, "coder"
				record.SessionID = fmt.Sprintf("session-%d", attempt)
				record.Format = "session.started"
				record.Provider = &history.ProviderReference{Namespace: "ns", WorkflowID: "job", RunID: "run", ActivityID: "activity", Attempt: attempt}
				record.Body = history.InlineBody([]byte(`{"model":{"backend":"codex","selection_policy":"default"}}`))
				require.NoError(t, repo.Ingest(ctx, []history.Record{record}))
				result, err := (history.WorkerTransformer{}).Transform(ctx, record, *record.Body.Inline)
				require.NoError(t, err)
				require.NoError(t, repo.Publish(ctx, record.ID, 0, 1, "processed", "", result))
				exit := record
				exit.ID += "-exit"
				exit.Sequence, exit.Format = 2, "process.exited"
				exit.Body = history.InlineBody([]byte(`{"exit_code":7,"error":"failed"}`))
				if attempt == 2 {
					exit.Body = history.InlineBody([]byte(`{"exit_code":0}`))
				}
				require.NoError(t, repo.Ingest(ctx, []history.Record{exit}))
				result, err = (history.WorkerTransformer{}).Transform(ctx, exit, *exit.Body.Inline)
				require.NoError(t, err)
				require.NoError(t, repo.Publish(ctx, exit.ID, 0, 1, "processed", "", result))
			}
			if !schedulerFirst {
				require.NoError(t, repo.Publish(ctx, scheduler.ID, 0, 1, "processed", "", completed))
			}
			view, err := repo.History(ctx, "job")
			require.NoError(t, err)
			require.Len(t, view.Attempts, 2)
			for _, attempt := range view.Attempts {
				encoded, err := json.Marshal(attempt)
				require.NoError(t, err)
				require.Contains(t, string(encoded), `"worker_observed":true`)
				if attempt.Attempt == 1 {
					require.Equal(t, "unknown", attempt.State)
				} else {
					require.Equal(t, "completed", attempt.State)
					require.Equal(t, "ImplementV1", attempt.ActivityType)
					require.JSONEq(t, `{"result":"accepted"}`, string(attempt.Details))
				}
			}
		})
	}
}
