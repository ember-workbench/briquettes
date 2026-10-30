package repositories

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/api/database/migrations"
	executionrepo "github.com/ember-workbench/briquettes/internal/api/repositories/executions"
	"github.com/ember-workbench/briquettes/internal/events"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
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
	execution := events.TemporalExecution{ID: events.TemporalExecutionID("namespace", "job", "run"), ExecutionID: "job", State: "running", CollectionStatus: "collecting", Temporal: events.TemporalReference{Namespace: "namespace", WorkflowID: "job", RunID: "run"}}
	require.NoError(t, repo.TrackExecution(ctx, execution))
	require.NoError(t, repo.TrackExecution(ctx, execution))
	tracked, err := repo.Collections(ctx, nil, 16)
	require.NoError(t, err)
	require.Len(t, tracked, 1)
	checkpoint := tracked[0]
	checkpoint.LastEventID = 1
	checkpoint.NextPage = []byte("page-two")
	record := source("first")
	record.TemporalExecutionID = execution.ID
	record.Temporal = &execution.Temporal
	require.NoError(t, repo.CommitCollection(ctx, 0, checkpoint, []events.Record{record}))
	tracked, err = repo.Collections(ctx, nil, 16)
	require.NoError(t, err)
	require.Equal(t, int64(1), tracked[0].LastEventID)
	require.Equal(t, []byte("page-two"), tracked[0].NextPage)
	checkpoint.LastEventID = 2
	conflicting := record
	conflicting.Body = events.InlineBody([]byte("conflict"))
	require.ErrorIs(t, repo.CommitCollection(ctx, 1, checkpoint, []events.Record{conflicting}), events.ErrConflict)
	tracked, err = repo.Collections(ctx, nil, 16)
	require.NoError(t, err)
	require.Equal(t, int64(1), tracked[0].LastEventID)
	require.NoError(t, repo.CommitCollection(ctx, 1, tracked[0], []events.Record{record}))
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
	view, err := executionrepo.New(pool).Detail(ctx, "job")
	require.NoError(t, err)
	require.Equal(t, "unavailable", view.TemporalExecutions[0].CollectionStatus)
	require.Contains(t, view.TemporalExecutions[0].CollectionError, "expired")
}

func TestTransformDerivedActivityIdentityAppearsInTimeline(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := testRepository(t, pool)
	record := source("temporal")
	require.NoError(t, repo.Ingest(ctx, []events.Record{record}))
	event := events.Event{AttemptID: "derived-attempt", StepID: "implement", Visit: 2, WorkerID: "coder", Type: "activity.completed", Payload: []byte(`{}`)}
	require.NoError(t, repo.Publish(ctx, "temporal", 0, 1, "processed", "", events.TransformResult{Events: []events.Event{event}}))
	page, err := repo.Events(ctx, events.Filter{ExecutionID: "job", AttemptID: "derived-attempt", IncludeRaw: true, Limit: 100})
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
	start.TemporalExecutionID = events.TemporalExecutionID("ns", "job", "run")
	end := start
	end.ID = "end"
	end.Sequence = 10
	require.NoError(t, repo.Ingest(ctx, []events.Record{start, end}))
	at := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	initial := events.TransformResult{Projection: events.Projection{Execution: &executionmodel.Execution{ID: "job", State: "running"}, TemporalExecution: &events.TemporalExecution{ID: start.TemporalExecutionID, ExecutionID: "job", State: "running", CollectionStatus: "collecting"}, Order: &events.ProjectionOrder{Sequence: 1, ExecutionStartedAt: at}}}
	closed := events.TransformResult{Projection: events.Projection{Execution: &executionmodel.Execution{ID: "job", State: "failed"}, TemporalExecution: &events.TemporalExecution{ID: start.TemporalExecutionID, ExecutionID: "job", State: "failed", CollectionStatus: "collecting"}, Order: &events.ProjectionOrder{Sequence: 10, ExecutionStartedAt: at}}}
	require.NoError(t, repo.Publish(ctx, "start", 0, 1, "processed", "", initial))
	require.NoError(t, repo.Publish(ctx, "end", 0, 1, "processed", "", closed))
	require.NoError(t, repo.Publish(ctx, "start", 1, 2, "processed", "", initial))
	view, err := executionrepo.New(pool).Detail(ctx, "job")
	require.NoError(t, err)
	require.Equal(t, "failed", view.Execution.State)
	require.Equal(t, "failed", view.TemporalExecutions[0].State)
}
