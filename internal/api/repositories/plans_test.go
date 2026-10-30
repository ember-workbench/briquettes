package repositories

import (
	"context"
	"encoding/json"
	"fmt"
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

func TestSavePlanAndExecutionAtomic(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := executionrepo.New(pool)
	plan := plans.Plan{ID: "plan-1", RepositoryID: "project", Workflow: "report", Inputs: map[string]string{"task_title": "original"}}
	snapshot := executionmodel.Snapshot{ExecutionID: "run-1", RepositoryID: "project", Request: executionmodel.RequestContext{Workflow: "report"}, Inputs: map[string]string{"task_title": "original", "default": "resolved"}}
	first, err := repo.SavePlanAndExecution(ctx, plan, snapshot, time.Hour)
	require.NoError(t, err)
	plan.ID = "unused-plan"
	plan.Inputs["task_title"] = "changed"
	second, err := repo.SavePlanAndExecution(ctx, plan, snapshot, time.Minute)
	require.NoError(t, err)
	require.Equal(t, first, second)
	require.Equal(t, "original", second.Plan.Inputs["task_title"])
	var count int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM plans").Scan(&count))
	require.Equal(t, 1, count)
	listed, err := executionrepo.New(pool).Executions(ctx, executionmodel.Filter{Limit: 100})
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
	_, err := pool.Exec(ctx, "INSERT INTO executions(id,recorded_cursor) VALUES('orphan',1)")
	require.Error(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO executions(id,plan_id,recorded_cursor,accepted_snapshot,execution_timeout_ns)
        VALUES('orphan','missing',1,'{}',1)`)
	require.Error(t, err, "foreign key rejects a non-existent plan")
	require.ErrorIs(t, eventrepo.New(pool).Ingest(ctx, []events.Record{source("unknown")}), events.ErrNotFound)
}

func TestConcurrentSubmissionKeepsOnePlan(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	repo := executionrepo.New(pool)
	type outcome struct {
		saved executionmodel.SavedExecution
		err   error
	}
	results := make(chan outcome, 8)
	for i := 0; i < 8; i++ {
		go func(i int) {
			plan := plans.Plan{ID: fmt.Sprintf("plan-%d", i), RepositoryID: "repo", Workflow: "report", Inputs: map[string]string{"value": fmt.Sprint(i)}}
			saved, err := repo.SavePlanAndExecution(ctx, plan, executionmodel.Snapshot{ExecutionID: "same-run", Inputs: plan.Inputs}, time.Hour)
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
	_, err := pool.Exec(ctx, `INSERT INTO executions(id,plan_id,repository,workflow,state,recorded_cursor,accepted_snapshot,execution_timeout_ns)
        SELECT 'another-run',plan_id,repository,workflow,'queued',recorded_cursor+1,accepted_snapshot,execution_timeout_ns FROM executions WHERE id='same-run'`)
	require.NoError(t, err, "plan relationship already allows multiple runs")
}

func TestFailedRunSaveRollsBackPlan(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	_, err := executionrepo.New(pool).SavePlanAndExecution(ctx, plans.Plan{ID: "plan", RepositoryID: "repo", Workflow: "report"}, executionmodel.Snapshot{ExecutionID: "run"}, 0)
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
	record.TemporalExecutionID = "engine-execution"
	require.NoError(t, repo.Ingest(ctx, []events.Record{record}))
	require.NoError(t, repo.Publish(ctx, record.ID, 0, 1, events.ProcessingProcessed, "", events.TransformResult{
		Events:     []events.Event{{Type: "execution.completed", Payload: json.RawMessage(`{"result":{"outcome":"changes_requested","visits":[]}}`)}},
		Projection: events.Projection{Execution: &executionmodel.Execution{ID: "job", State: "completed"}, TemporalExecution: &events.TemporalExecution{ID: "engine-execution", ExecutionID: "job", State: "completed"}},
	}))
	run, err := executionrepo.New(pool).Execution(ctx, "job")
	require.NoError(t, err)
	require.NotNil(t, run.ExecutionResult)
	require.Equal(t, "changes_requested", run.ExecutionResult.Outcome)
}
