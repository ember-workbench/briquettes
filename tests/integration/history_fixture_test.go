package integration

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	eventrepo "github.com/ember-workbench/briquettes/internal/api/repositories/events"
	executionrepo "github.com/ember-workbench/briquettes/internal/api/repositories/executions"
	"github.com/ember-workbench/briquettes/internal/events"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/plans"
)

func seedExecution(t *testing.T, repo *executionrepo.Repository, id, repository string) {
	t.Helper()
	_, err := repo.SavePlanAndExecution(context.Background(), plans.Plan{ID: "plan-" + id, RepositoryID: repository, Workflow: "change", Inputs: map[string]string{}},
		executionmodel.Snapshot{
			ExecutionID:  id,
			RepositoryID: repository,
			Request:      executionmodel.RequestContext{Workflow: "change"},
		}, time.Hour)
	require.NoError(t, err)
}

func seededEventRepository(t *testing.T, pool *pgxpool.Pool) *eventrepo.Repository {
	t.Helper()
	repo := executionrepo.New(pool)
	seedExecution(t, repo, "job", "https://github.com/example/repo")
	return eventrepo.New(pool)
}

func workerOutputRecord(id string) events.Record {
	return events.Record{
		EnvelopeVersion: 2,
		ID:              id,
		ExecutionID:     "job",
		Source:          "worker",
		Format:          "output.chunk",
		FormatVersion:   "1",
		CapturedAt:      time.Date(2026, 10, 20, 12, 0, 0, 123, time.UTC),
		Sequence:        1,
		Body:            events.InlineBody([]byte{0xff, 0, 10, 0x80}),
	}
}
