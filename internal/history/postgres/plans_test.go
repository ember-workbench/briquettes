package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/migrations"
	"github.com/stretchr/testify/require"
)

func TestSavePlanAndRunAtomic(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := New(pool)
	plan := execution.Plan{ID: "plan-1", RepositoryID: "project", Workflow: "report", Inputs: map[string]string{"task_title": "original"}}
	snapshot := definition.Execution{RunID: "run-1", RepositoryID: "project", Request: definition.RequestContext{Workflow: "report"}, Inputs: map[string]string{"task_title": "original", "default": "resolved"}}
	first, err := repo.SavePlanAndRun(ctx, plan, snapshot, time.Hour)
	require.NoError(t, err)
	plan.ID = "unused-plan"
	plan.Inputs["task_title"] = "changed"
	second, err := repo.SavePlanAndRun(ctx, plan, snapshot, time.Minute)
	require.NoError(t, err)
	require.Equal(t, first, second)
	require.Equal(t, "original", second.Plan.Inputs["task_title"])
	var count int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM plans").Scan(&count))
	require.Equal(t, 1, count)
	listed, err := repo.Runs(ctx, history.RunFilter{Limit: 100})
	require.NoError(t, err)
	require.Len(t, listed.Items, 1)
	require.Equal(t, "queued", listed.Items[0].State)
	require.NoError(t, repo.ConfirmStart(ctx, "run-1"))
	saved, err := repo.Submission(ctx, "run-1")
	require.NoError(t, err)
	require.True(t, saved.Confirmed)
}

func TestPlanForeignKeyAndUnknownIntake(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	_, err := pool.Exec(ctx, "INSERT INTO runs(id,recorded_cursor) VALUES('orphan',1)")
	require.Error(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO runs(id,plan_id,recorded_cursor,accepted_snapshot,execution_timeout_ns)
        VALUES('orphan','missing',1,'{}',1)`)
	require.Error(t, err, "foreign key rejects a non-existent plan")
	require.ErrorIs(t, New(pool).Ingest(ctx, []history.Record{source("unknown")}), history.ErrNotFound)
}

func TestConcurrentSubmissionKeepsOnePlan(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := New(pool)
	type outcome struct {
		saved definition.SavedRun
		err   error
	}
	results := make(chan outcome, 8)
	for i := 0; i < 8; i++ {
		go func(i int) {
			plan := execution.Plan{ID: fmt.Sprintf("plan-%d", i), RepositoryID: "repo", Workflow: "report", Inputs: map[string]string{"value": fmt.Sprint(i)}}
			saved, err := repo.SavePlanAndRun(ctx, plan, definition.Execution{RunID: "same-run", Inputs: plan.Inputs}, time.Hour)
			results <- outcome{saved, err}
		}(i)
	}
	first := <-results
	require.NoError(t, first.err)
	for i := 1; i < 8; i++ {
		next := <-results
		require.NoError(t, next.err)
		require.Equal(t, first.saved, next.saved)
	}
	var count int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM plans").Scan(&count))
	require.Equal(t, 1, count)
	_, err := pool.Exec(ctx, `INSERT INTO runs(id,plan_id,repository,workflow,state,recorded_cursor,accepted_snapshot,execution_timeout_ns)
        SELECT 'another-run',plan_id,repository,workflow,'queued',recorded_cursor+1,accepted_snapshot,execution_timeout_ns FROM runs WHERE id='same-run'`)
	require.NoError(t, err, "plan relationship already allows multiple runs")
}

func TestFailedRunSaveRollsBackPlan(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	_, err := New(pool).SavePlanAndRun(ctx, execution.Plan{ID: "plan", RepositoryID: "repo", Workflow: "report"}, definition.Execution{RunID: "run"}, 0)
	require.Error(t, err)
	var count int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM plans").Scan(&count))
	require.Zero(t, count)
}

func TestRecordedRunKeepsBusinessOutcome(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := testRepository(t, pool)
	record := source("completed")
	record.ExecutionID = "engine-execution"
	require.NoError(t, repo.Ingest(ctx, []history.Record{record}))
	require.NoError(t, repo.Publish(ctx, record.ID, 0, 1, history.ProcessingProcessed, "", history.TransformResult{
		Events:     []history.Event{{Type: "execution.completed", Payload: json.RawMessage(`{"result":{"outcome":"changes_requested","history":[]}}`)}},
		Projection: history.Projection{Run: &history.Run{ID: "job", State: "completed"}, Execution: &history.Execution{ID: "engine-execution", RunID: "job", State: "completed"}},
	}))
	run, err := repo.Run(ctx, "job")
	require.NoError(t, err)
	require.NotNil(t, run.ExecutionResult)
	require.Equal(t, "changes_requested", run.ExecutionResult.Outcome)
}
