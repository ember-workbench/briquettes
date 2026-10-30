package repositories

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/api/database/migrations"
	"github.com/ember-workbench/briquettes/internal/events"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

func TestProjectionWriteFailureRollsBackPublishedEvents(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := testRepository(t, pool)
	record := events.Record{EnvelopeVersion: 2, ID: "atomic-source", ExecutionID: "job", Source: "worker", Format: "output.chunk", FormatVersion: "1", CapturedAt: time.Now().UTC(), Sequence: 1, Stream: "stdout", Body: events.InlineBody([]byte("original output"))}
	require.NoError(t, repo.Ingest(ctx, []events.Record{record}))
	pending, err := repo.Pending(ctx)
	require.NoError(t, err)
	// Force a real projection SQL failure after the transaction has inserted events.
	_, err = pool.Exec(ctx, `ALTER TABLE step_visits ADD CONSTRAINT reject_test_projection CHECK (false)`)
	require.NoError(t, err)
	result := events.TransformResult{Events: []events.Event{{Type: "fixture.observed", Payload: json.RawMessage(`{"preserved":true}`)}}, Projection: events.Projection{Visit: &executionmodel.Visit{TemporalExecutionID: "temporal", StepID: "measure", Visit: 1}, Order: &events.ProjectionOrder{Sequence: 1}}}
	err = repo.Publish(ctx, record.ID, pending.Processing.Generation, 1, "processed", "", result)
	require.Error(t, err)
	page, err := repo.Events(ctx, events.Filter{ExecutionID: "job", Limit: 100})
	require.NoError(t, err)
	require.Empty(t, page.Items)
	stillPending, err := repo.Pending(ctx)
	require.NoError(t, err)
	require.Equal(t, record.ID, stillPending.Record.ID)
	require.Equal(t, pending.Processing, stillPending.Processing)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	require.ErrorIs(t, repo.Publish(canceled, record.ID, pending.Processing.Generation, 1, "processed", "", result), context.Canceled)
	_, err = pool.Exec(ctx, `ALTER TABLE step_visits DROP CONSTRAINT reject_test_projection`)
	require.NoError(t, err)
	require.NoError(t, repo.Publish(ctx, record.ID, pending.Processing.Generation, 1, "processed", "", result))
	page, err = repo.Events(ctx, events.Filter{ExecutionID: "job", Limit: 100})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
}
