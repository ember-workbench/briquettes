package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/migrations"
	"github.com/stretchr/testify/require"
)

func TestCollectionCommitsOriginalsAndCheckpointAtomically(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := testRepository(t, pool)
	start, err := repo.CaptureStart(ctx)
	require.NoError(t, err)
	again, err := repo.CaptureStart(ctx)
	require.NoError(t, err)
	require.Equal(t, start, again)
	execution := history.Execution{ID: history.ExecutionID("namespace", "job", "run"), RunID: "job", State: "running", CollectionStatus: "collecting", Provider: history.ProviderReference{Namespace: "namespace", WorkflowID: "job", RunID: "run"}}
	require.NoError(t, repo.TrackExecution(ctx, execution))
	require.NoError(t, repo.TrackExecution(ctx, execution))
	tracked, err := repo.Collections(ctx, nil, 16)
	require.NoError(t, err)
	require.Len(t, tracked, 1)
	checkpoint := tracked[0]
	checkpoint.LastEventID = 1
	checkpoint.NextPage = []byte("page-two")
	record := source("first")
	record.ExecutionID = execution.ID
	record.Provider = &execution.Provider
	require.NoError(t, repo.CommitCollection(ctx, 0, checkpoint, []history.Record{record}))
	tracked, err = repo.Collections(ctx, nil, 16)
	require.NoError(t, err)
	require.Equal(t, int64(1), tracked[0].LastEventID)
	require.Equal(t, []byte("page-two"), tracked[0].NextPage)
	checkpoint.LastEventID = 2
	conflicting := record
	conflicting.Body = history.InlineBody([]byte("conflict"))
	require.ErrorIs(t, repo.CommitCollection(ctx, 1, checkpoint, []history.Record{conflicting}), history.ErrConflict)
	tracked, err = repo.Collections(ctx, nil, 16)
	require.NoError(t, err)
	require.Equal(t, int64(1), tracked[0].LastEventID)
	require.NoError(t, repo.CommitCollection(ctx, 1, tracked[0], []history.Record{record}))
	excluded, err := repo.Collections(ctx, []string{execution.ID}, 16)
	require.NoError(t, err)
	require.Empty(t, excluded)
	checkpoint = tracked[0]
	checkpoint.Status = "unavailable"
	checkpoint.Diagnostic = "provider retention expired"
	require.NoError(t, repo.CommitCollection(ctx, 1, checkpoint, nil))
	tracked, err = repo.Collections(ctx, nil, 16)
	require.NoError(t, err)
	require.Empty(t, tracked)
	view, err := repo.History(ctx, "job")
	require.NoError(t, err)
	require.Equal(t, "unavailable", view.Executions[0].CollectionStatus)
	require.Contains(t, view.Executions[0].CollectionError, "expired")
}

func TestTransformDerivedActivityIdentityAppearsInTimeline(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := testRepository(t, pool)
	record := source("scheduler")
	require.NoError(t, repo.Ingest(ctx, []history.Record{record}))
	event := history.Event{Correlation: history.Correlation{AttemptID: "derived-attempt", StepID: "implement", Visit: 2, WorkerID: "coder"}, Type: "activity.completed", Payload: []byte(`{}`)}
	require.NoError(t, repo.Publish(ctx, "scheduler", 0, 1, "processed", "", history.TransformResult{Events: []history.Event{event}}))
	page, err := repo.Events(ctx, history.Filter{RunID: "job", AttemptID: "derived-attempt", IncludeRaw: true, Limit: 100})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Equal(t, "implement", page.Items[0].StepID)
	require.Equal(t, 2, page.Items[0].Visit)
}

func TestSchedulerProjectionOrderSurvivesReprocessingEarlierSource(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := testRepository(t, pool)
	start := source("start")
	start.ExecutionID = history.ExecutionID("ns", "job", "run")
	end := start
	end.ID = "end"
	end.Sequence = 10
	require.NoError(t, repo.Ingest(ctx, []history.Record{start, end}))
	at := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	initial := history.TransformResult{Projection: history.Projection{Run: &history.Run{ID: "job", State: "running"}, Execution: &history.Execution{ID: start.ExecutionID, RunID: "job", State: "running", CollectionStatus: "collecting"}, Order: &history.ProjectionOrder{Sequence: 1, ExecutionStartedAt: at}}}
	closed := history.TransformResult{Projection: history.Projection{Run: &history.Run{ID: "job", State: "failed"}, Execution: &history.Execution{ID: start.ExecutionID, RunID: "job", State: "failed", CollectionStatus: "collecting"}, Order: &history.ProjectionOrder{Sequence: 10, ExecutionStartedAt: at}}}
	require.NoError(t, repo.Publish(ctx, "start", 0, 1, "processed", "", initial))
	require.NoError(t, repo.Publish(ctx, "end", 0, 1, "processed", "", closed))
	require.NoError(t, repo.Publish(ctx, "start", 1, 2, "processed", "", initial))
	view, err := repo.History(ctx, "job")
	require.NoError(t, err)
	require.Equal(t, "failed", view.Run.State)
	require.Equal(t, "failed", view.Executions[0].State)
}
