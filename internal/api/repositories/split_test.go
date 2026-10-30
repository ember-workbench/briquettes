package repositories

import (
	"context"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/api/database/migrations"
	eventrepo "github.com/ember-workbench/briquettes/internal/api/repositories/events"
	executionrepo "github.com/ember-workbench/briquettes/internal/api/repositories/executions"
	"github.com/ember-workbench/briquettes/internal/events"
)

func TestSplitRepositoriesSharePublicationCursor(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	executions := executionrepo.New(pool)
	originals := eventrepo.New(pool)
	seedRun(t, executions, "job", "repo")
	first, err := executions.Execution(ctx, "job")
	require.NoError(t, err)
	require.NoError(t, originals.Ingest(ctx, []events.Record{source("shared")}))
	require.NoError(t, originals.Publish(ctx, "shared", 0, 1, "processed", "", events.TransformResult{Events: []events.Event{{Type: "usage"}}}))
	page, err := originals.Events(ctx, events.Filter{ExecutionID: "job", Limit: 100})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	seedRun(t, executions, "second", "repo")
	second, err := executions.Execution(ctx, "second")
	require.NoError(t, err)
	firstCursor, err := strconv.ParseInt(first.RecordedCursor, 10, 64)
	require.NoError(t, err)
	eventCursor, err := strconv.ParseInt(page.Items[0].Cursor, 10, 64)
	require.NoError(t, err)
	secondCursor, err := strconv.ParseInt(second.RecordedCursor, 10, 64)
	require.NoError(t, err)
	require.Less(t, firstCursor, eventCursor)
	require.Less(t, eventCursor, secondCursor)
}
