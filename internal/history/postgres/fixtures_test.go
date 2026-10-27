package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/stretchr/testify/require"
)

func seedRun(t *testing.T, repo *Repository, id, repository string) {
	t.Helper()
	_, err := repo.SavePlanAndRun(context.Background(), execution.Plan{ID: "plan-" + id, RepositoryID: repository, Workflow: "change", Inputs: map[string]string{}},
		definition.Execution{RunID: id, RepositoryID: repository, Request: definition.RequestContext{Workflow: "change"}}, time.Hour)
	require.NoError(t, err)
}

func testRepository(t *testing.T, pool *pgxpool.Pool) *Repository {
	t.Helper()
	repo := New(pool)
	seedRun(t, repo, "job", "https://github.com/example/repo")
	return repo
}
