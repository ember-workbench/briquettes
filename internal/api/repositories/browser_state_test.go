package repositories

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/api/database/migrations"
	executionrepo "github.com/ember-workbench/briquettes/internal/api/repositories/executions"
	"github.com/ember-workbench/briquettes/internal/events"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

func TestOutputQueryFiltersEngineHistoryAndPreservesCursor(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := testRepository(t, pool)
	output := source("agent-output")
	output.Source = "codex"
	output.StepID = "implement"
	output.Visit = 1
	output.TemporalExecutionID = "engine"
	engine := source("engine-original")
	engine.Source = "temporal"
	engine.Format = "temporal.history"
	require.NoError(t, repo.Ingest(ctx, []events.Record{output, engine}))
	outputResult := events.TransformResult{
		Events: []events.Event{{
			Type:    "message.completed",
			Payload: json.RawMessage(`{"item":{"id":"message","text":"hello"}}`),
		}},
	}
	engineResult := events.TransformResult{
		Events: []events.Event{{
			Type:    "execution.started",
			Payload: json.RawMessage(`{"temporal_event":{"private":"engine-history"}}`),
		}},
	}
	require.NoError(t, repo.Publish(ctx, output.ID, 0, 1, "processed", "", outputResult))
	require.NoError(t, repo.Publish(ctx, engine.ID, 0, 1, "processed", "", engineResult))
	all, err := repo.Events(ctx, events.Filter{ExecutionID: "job", Limit: 100})
	require.NoError(t, err)
	require.Len(t, all.Items, 2)
	outputPage, err := repo.Events(ctx, events.Filter{ExecutionID: "job", Limit: 100, OutputOnly: true})
	require.NoError(t, err)
	require.Len(t, outputPage.Items, 1)
	require.Equal(t, "codex", outputPage.Items[0].Source)
	require.Equal(t, all.NextCursor, outputPage.NextCursor, "skipped engine observations must not stall resume")
	require.NotEmpty(t, outputPage.Items[0].VisitID)
	original, err := repo.Record(ctx, "job", output.ID)
	require.NoError(t, err)
	require.Equal(t, outputPage.Items[0].VisitID, original.VisitID)
	detail, err := executionrepo.New(pool).Detail(ctx, "job")
	require.NoError(t, err)
	require.Len(t, detail.Visits, 1)
	require.Equal(t, detail.Visits[0].ID, outputPage.Items[0].VisitID)
}

func TestSessionOnlyVisitsUseCaptureOccurrenceNotOpaqueIDOrder(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := testRepository(t, pool)
	first := source("first-session")
	first.SessionID = "z-earlier"
	first.StepID = "implement"
	first.Visit = 1
	first.CapturedAt = time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC)
	second := source("second-session")
	second.SessionID = "a-later"
	second.StepID = "review"
	second.Visit = 1
	second.CapturedAt = first.CapturedAt.Add(time.Minute)
	require.NoError(t, repo.Ingest(ctx, []events.Record{second, first}))
	for _, record := range []events.Record{second, first} {
		result := events.TransformResult{
			Projection: events.Projection{
				Session: &events.Session{
					Correlation: record.Correlation,
					ID:          record.SessionID,
					State:       "running",
				},
			},
		}
		require.NoError(t, repo.Publish(ctx, record.ID, 0, 1, "processed", "", result))
	}
	// A later visit can already have a scheduler projection while earlier history
	// is still missing. That must not move it ahead of the captured earlier visit.
	require.NoError(t, repo.Ingest(ctx, []events.Record{source("later-visit")}))
	laterVisit := events.TransformResult{
		Projection: events.Projection{
			Visit: &executionmodel.Visit{
				StepID:   "review",
				Visit:    1,
				WorkerID: "reviewer",
			},
		},
	}
	require.NoError(t, repo.Publish(ctx, "later-visit", 0, 1, "processed", "", laterVisit))
	detail, err := executionrepo.New(pool).Detail(ctx, "job")
	require.NoError(t, err)
	require.Len(t, detail.Visits, 2)
	require.Len(t, detail.VisitOrder, 2)
	visits := make(map[string]executionmodel.Visit, len(detail.Visits))
	for _, visit := range detail.Visits {
		visits[visit.ID] = visit
	}
	require.Equal(t, "implement", visits[detail.VisitOrder[0]].StepID)
	require.Equal(t, "review", visits[detail.VisitOrder[1]].StepID)
	require.Len(t, detail.Sessions, 2)
	require.Equal(t, "z-earlier", detail.Sessions[0].ID)
	require.Equal(t, "a-later", detail.Sessions[1].ID)
}
