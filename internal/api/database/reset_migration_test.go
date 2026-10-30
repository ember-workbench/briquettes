package database

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/api/database/migrations"
	executionrepo "github.com/ember-workbench/briquettes/internal/api/repositories/executions"
)

func TestResetExecutionDataMigration(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 6))
	_, err := pool.Exec(ctx, `
INSERT INTO plans(id,repository,workflow,inputs) VALUES('reset-plan','project','report','{}');
INSERT INTO executions(id,plan_id,repository,workflow,recorded_cursor,accepted_snapshot,execution_timeout_ns)
 VALUES('reset-execution','reset-plan','project','report',41,'{}',1000000000);
INSERT INTO temporal_executions(id,execution_id,body) VALUES('reset-temporal','reset-execution','{}');
INSERT INTO step_visits(id,execution_id,body) VALUES('reset-visit','reset-execution','{"visit":1}');
INSERT INTO activity_attempts(id,execution_id,body) VALUES('reset-attempt','reset-execution','{"attempt":1}');
INSERT INTO agent_sessions(id,execution_id,body) VALUES('reset-session','reset-execution','{}');
INSERT INTO source_records(id,execution_id,source,source_sequence,captured_at,envelope,content_digest)
 VALUES('reset-source','reset-execution','worker',1,clock_timestamp(),'{}',decode('00','hex'));
INSERT INTO source_processing(record_id) VALUES('reset-source');
INSERT INTO execution_events(cursor,record_id,generation,ordinal,execution_id,source,event_type,body)
 VALUES(40,'reset-source',1,1,'reset-execution','worker','session.started','{}');
INSERT INTO temporal_collections(temporal_execution_id,execution_id,namespace,temporal_run_id)
 VALUES('reset-temporal','reset-execution','default','raw-temporal');
UPDATE event_publication SET value=41 WHERE singleton;
UPDATE temporal_collection_state SET capture_start='2000-01-01T00:00:00Z' WHERE singleton;
`)
	require.NoError(t, err)
	tables := []string{"plans", "executions", "temporal_executions", "step_visits", "activity_attempts", "agent_sessions", "source_records", "source_processing", "execution_events", "temporal_collections"}
	for _, table := range tables {
		var count int
		require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()).Scan(&count))
		require.Equal(t, 1, count, table+" must contain reset evidence")
	}

	require.NoError(t, migrations.Run(ctx, dsn, 1))
	require.NoError(t, migrations.CheckSchema(ctx, pool))
	for _, table := range tables {
		var count int
		require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()).Scan(&count))
		require.Zero(t, count, table)
	}
	var cursor int64
	require.NoError(t, pool.QueryRow(ctx, "SELECT value FROM event_publication WHERE singleton").Scan(&cursor))
	require.Equal(t, int64(41), cursor)
	var captureStart time.Time
	require.NoError(t, pool.QueryRow(ctx, "SELECT capture_start FROM temporal_collection_state WHERE singleton").Scan(&captureStart))
	require.True(t, captureStart.After(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)))

	seedRun(t, executionrepo.New(pool), "after-reset", "project")
	require.NoError(t, pool.QueryRow(ctx, "SELECT value FROM event_publication WHERE singleton").Scan(&cursor))
	require.Greater(t, cursor, int64(41), "new submissions must not reuse published cursors")
	// A data-only downgrade cannot restore discarded rows and must preserve new data.
	require.NoError(t, migrations.Run(ctx, dsn, -1))
	var count int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM executions WHERE id='after-reset'").Scan(&count))
	require.Equal(t, 1, count)
	var retained int64
	require.NoError(t, pool.QueryRow(ctx, "SELECT value FROM event_publication WHERE singleton").Scan(&retained))
	require.Equal(t, cursor, retained)
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	require.NoError(t, migrations.CheckSchema(ctx, pool))
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM executions").Scan(&count))
	require.Zero(t, count)
}
