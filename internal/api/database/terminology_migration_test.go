package database

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/api/database/migrations"
	eventrepo "github.com/ember-workbench/briquettes/internal/api/repositories/events"
	executionrepo "github.com/ember-workbench/briquettes/internal/api/repositories/executions"
	"github.com/ember-workbench/briquettes/internal/events"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/plans"
)

func TestExecutionTerminologyUpgradeAndDownUp(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 5))
	_, err := pool.Exec(ctx, `INSERT INTO plans(id,repository,workflow,inputs) VALUES('before-plan','project','report','{}');
 INSERT INTO runs(id,plan_id,repository,workflow,state,recorded_cursor,accepted_snapshot,execution_timeout_ns)
 VALUES('before','before-plan','project','report','completed',41,'{"run_id":"before"}',1000000000);
 INSERT INTO executions(id,run_id,body) VALUES('old-temporal','before','{"run_id":"before","provider":{"run_id":"sdk-old"}}');
 UPDATE history_publication SET value=41 WHERE singleton`)
	require.NoError(t, err)
	require.NoError(t, migrations.Run(ctx, dsn, 1))
	var version int
	var dirty bool
	require.NoError(t, pool.QueryRow(ctx, "SELECT version,dirty FROM schema_migrations").Scan(&version, &dirty))
	require.Equal(t, 6, version)
	require.False(t, dirty)
	var count int
	require.NoError(t, pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM executions)+(SELECT count(*) FROM temporal_executions)+(SELECT count(*) FROM plans)`).Scan(&count))
	require.Zero(t, count)
	var cursor int64
	require.NoError(t, pool.QueryRow(ctx, `SELECT value FROM event_publication WHERE singleton`).Scan(&cursor))
	require.Equal(t, int64(41), cursor)
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='source_records' AND column_name IN ('execution_id','temporal_execution_id')`).Scan(&count))
	require.Equal(t, 2, count)
	repo := executionrepo.New(pool)
	_, err = repo.SavePlanAndExecution(ctx, plans.Plan{ID: "after-plan", RepositoryID: "project", Workflow: "report", Inputs: map[string]string{}}, executionmodel.Snapshot{ExecutionID: "after", RepositoryID: "project", Request: executionmodel.RequestContext{Workflow: "report"}}, time.Hour)
	require.NoError(t, err)
	temporalID := events.TemporalExecutionID("namespace", "after", "sdk-new")
	record := events.Record{EnvelopeVersion: 2, ID: "after-source", ExecutionID: "after", TemporalExecutionID: temporalID, Source: "worker", Format: "output.chunk", FormatVersion: "1", Sequence: 1, CapturedAt: time.Now().UTC(), Temporal: &events.TemporalReference{Namespace: "namespace", WorkflowID: "after", RunID: "sdk-new"}, Body: events.InlineBody([]byte("source bytes"))}
	require.NoError(t, eventrepo.New(pool).Ingest(ctx, []events.Record{record}))
	var application, temporal string
	require.NoError(t, pool.QueryRow(ctx, `SELECT execution_id,temporal_execution_id FROM source_records WHERE id='after-source'`).Scan(&application, &temporal))
	require.Equal(t, "after", application)
	require.Equal(t, temporalID, temporal)
	detail, err := executionrepo.New(pool).Detail(ctx, "after")
	require.NoError(t, err)
	require.Equal(t, "sdk-new", detail.TemporalExecutions[0].Temporal.RunID)
	require.NoError(t, pool.QueryRow(ctx, `SELECT value FROM event_publication WHERE singleton`).Scan(&cursor))
	require.Greater(t, cursor, int64(41))
	require.NoError(t, migrations.Run(ctx, dsn, -1))
	var retained int64
	require.NoError(t, pool.QueryRow(ctx, `SELECT value FROM history_publication WHERE singleton`).Scan(&retained))
	require.Equal(t, cursor, retained)
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM runs`).Scan(&count))
	require.Zero(t, count)
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	require.NoError(t, migrations.CheckSchema(ctx, pool))
	require.NoError(t, pool.QueryRow(ctx, `SELECT value FROM event_publication WHERE singleton`).Scan(&retained))
	require.Equal(t, cursor, retained)
}

func TestExecutionTerminologyFreshInstall(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	require.NoError(t, migrations.CheckSchema(ctx, pool))
	var count int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema=current_schema() AND table_name IN ('executions','temporal_executions','event_publication','temporal_collections','temporal_collection_state')`).Scan(&count))
	require.Equal(t, 5, count)
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema=current_schema() AND table_name IN ('runs','jobs','history_publication','collector_executions','collector_state')`).Scan(&count))
	require.Zero(t, count)
}
