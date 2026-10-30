package repositories

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/api/database/migrations"
	executionrepo "github.com/ember-workbench/briquettes/internal/api/repositories/executions"
	"github.com/ember-workbench/briquettes/internal/events"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

// These fixtures publish the persisted representation already produced by the
// scheduler transformer, without adding ordering fields to legacy projections.
func TestHistoryOrdersLegacyEvidenceByExecutionJourney(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := testRepository(t, pool)
	start := time.Date(2026, 10, 20, 12, 0, 0, 0, time.UTC)
	type fixture struct {
		record events.Record
		result events.TransformResult
	}
	var fixtures []fixture
	for executionIndex, executionID := range []string{"z-original", "a-later"} {
		startedAt := start.Add(time.Duration(executionIndex) * time.Hour)
		for index, visit := range []executionmodel.Visit{
			{StepID: "implement", Visit: 1}, {StepID: "checks", Visit: 1},
			{StepID: "implement", Visit: 2}, {StepID: "checks", Visit: 2},
			{StepID: "implement", Visit: 9}, {StepID: "checks", Visit: 9},
			{StepID: "implement", Visit: 10}, {StepID: "checks", Visit: 10},
		} {
			visit.TemporalExecutionID = executionID
			activityID := fmt.Sprintf("%s/%d", visit.StepID, visit.Visit)
			for _, attempt := range []int{1, 2, 10} {
				sequence := int64(index*10 + attempt + 1)
				id := fmt.Sprintf("%s-%d-%d", executionID, index, attempt)
				record := source(id)
				record.Source, record.TemporalExecutionID, record.Sequence = "temporal", executionID, sequence
				payload, err := json.Marshal(map[string]any{"temporal_reference": map[string]any{"activity_id": activityID}})
				require.NoError(t, err)
				fixtures = append(fixtures, fixture{record, events.TransformResult{
					Events: []events.Event{{StepID: visit.StepID, Visit: visit.Visit, Type: "activity.started", Payload: payload}},
					Projection: events.Projection{
						TemporalExecution: &events.TemporalExecution{ID: executionID, ExecutionID: "job", State: "running", StartedAt: &startedAt},
						Visit:             &visit,
						Attempt: &executionmodel.Attempt{
							ID:                  fmt.Sprintf("%s-%02d-%02d", executionID, 99-index, 99-attempt),
							TemporalExecutionID: executionID,
							StepID:              visit.StepID,
							Visit:               visit.Visit,
							ActivityID:          activityID,
							Attempt:             attempt,
						},
						Order: &events.ProjectionOrder{Sequence: sequence, ExecutionStartedAt: startedAt},
					},
				}})
			}
		}
	}
	// Ingest and publish in reverse scheduler order; reprocessing publishes yet
	// another cursor order, which must have no effect on journey chronology.
	for index := len(fixtures) - 1; index >= 0; index-- {
		require.NoError(t, repo.Ingest(ctx, []events.Record{fixtures[index].record}))
		require.NoError(t, repo.Publish(ctx, fixtures[index].record.ID, 0, 1, "processed", "", fixtures[index].result))
	}
	assertJourney := func() {
		t.Helper()
		view, err := executionrepo.New(pool).Detail(ctx, "job")
		require.NoError(t, err)
		require.Equal(t, []string{"z-original", "a-later"}, []string{view.TemporalExecutions[0].ID, view.TemporalExecutions[1].ID})
		var visits []string
		for _, visit := range view.Visits {
			visits = append(visits, fmt.Sprintf("%s:%s:%d", visit.TemporalExecutionID, visit.StepID, visit.Visit))
		}
		require.Equal(t, []string{
			"z-original:implement:1", "z-original:checks:1",
			"z-original:implement:2", "z-original:checks:2",
			"z-original:implement:9", "z-original:checks:9",
			"z-original:implement:10", "z-original:checks:10",
			"a-later:implement:1", "a-later:checks:1",
			"a-later:implement:2", "a-later:checks:2",
			"a-later:implement:9", "a-later:checks:9",
			"a-later:implement:10", "a-later:checks:10",
		}, visits)
		for index, attempt := range view.Attempts {
			visit := view.Visits[index/3]
			require.Equal(t, visit.TemporalExecutionID, attempt.TemporalExecutionID)
			require.Equal(t, visit.StepID, attempt.StepID)
			require.Equal(t, visit.Visit, attempt.Visit)
			require.Equal(t, []int{1, 2, 10}[index%3], attempt.Attempt)
		}
	}
	assertJourney()
	for index := range fixtures {
		require.NoError(t, repo.Reprocess(ctx, fixtures[index].record.ID))
		require.NoError(t, repo.Publish(ctx, fixtures[index].record.ID, 1, 1, "processed", "", fixtures[index].result))
	}
	assertJourney()
	// A superseded transformation assigned the earliest scheduler event to the
	// last visit. Only its selected replacement may contribute ordering evidence.
	stale := fixtures[0].result
	stale.Events = []events.Event{{StepID: "checks", Visit: 10, Type: "activity.started", Payload: fixtures[0].result.Events[0].Payload}}
	require.NoError(t, repo.Publish(ctx, fixtures[0].record.ID, 2, 1, "processed", "", stale))
	require.NoError(t, repo.Publish(ctx, fixtures[0].record.ID, 3, 1, "processed", "", fixtures[0].result))
	assertJourney()
	// A valid terminal result can have no completed visits. Its null history
	// must leave the available activity journey usable.
	empty := source("empty-completed-history")
	empty.Source, empty.TemporalExecutionID, empty.Sequence = "temporal", "z-original", 1000
	require.NoError(t, repo.Ingest(ctx, []events.Record{empty}))
	require.NoError(t, repo.Publish(ctx, empty.ID, 0, 1, "processed", "", events.TransformResult{
		Events: []events.Event{{Type: "execution.completed", Payload: json.RawMessage(`{"result":{"visits":null}}`)}},
	}))
	assertJourney()
}

func TestHistoryOrdersCompletedVisitsWithoutActivityEvidence(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := testRepository(t, pool)
	record := source("completed")
	record.Source, record.TemporalExecutionID, record.Sequence = "temporal", "run", 100
	require.NoError(t, repo.Ingest(ctx, []events.Record{record}))
	visits := []executionmodel.Visit{
		{TemporalExecutionID: "run", StepID: "implement", Visit: 9, Result: json.RawMessage(`{"kept":true}`)},
		{TemporalExecutionID: "run", StepID: "checks", Visit: 9},
		{TemporalExecutionID: "run", StepID: "implement", Visit: 10},
	}
	completedPayload := json.RawMessage(`{
  "result":{"visits":[
   {"invocation":{"step_id":"implement","visit":9}},
   {"invocation":{"step_id":"checks","visit":9}},
   {"invocation":{"step_id":"implement","visit":10}}
  ]}
 }`)

	require.NoError(t, repo.Publish(ctx, record.ID, 0, 1, "processed", "", events.TransformResult{
		Events: []events.Event{{Type: "execution.completed", Payload: completedPayload}},
		Projection: events.Projection{
			TemporalExecution: &events.TemporalExecution{
				ID:          "run",
				ExecutionID: "job",
				State:       "completed",
			},
			Visits: visits,
			Order:  &events.ProjectionOrder{Sequence: 100},
		},
	}))
	view, err := executionrepo.New(pool).Detail(ctx, "job")
	require.NoError(t, err)
	require.Empty(t, view.VisitOrder, "without per-visit occurrence evidence, preserve the ordered workflow result")
	require.JSONEq(t, `{"kept":true}`, string(view.Visits[0].Result))
	var journey []string
	for _, visit := range view.Visits {
		require.NotEmpty(t, visit.ID)
		require.Equal(t, "run", visit.TemporalExecutionID)
		journey = append(journey, fmt.Sprintf("%s/%d", visit.StepID, visit.Visit))
	}
	require.Equal(t, []string{"implement/9", "checks/9", "implement/10"}, journey)
}
