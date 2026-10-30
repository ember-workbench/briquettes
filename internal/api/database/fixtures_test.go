package database

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	executionrepo "github.com/ember-workbench/briquettes/internal/api/repositories/executions"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	"github.com/ember-workbench/briquettes/internal/workflows/plans"
)

func seedRun(t *testing.T, repo *executionrepo.Repository, id, repository string) {
	t.Helper()
	_, err := repo.SavePlanAndExecution(context.Background(), plans.Plan{ID: "plan-" + id, RepositoryID: repository, Workflow: "change", Inputs: map[string]string{}},
		executionmodel.Snapshot{ExecutionID: id, RepositoryID: repository, Request: executionmodel.RequestContext{Workflow: "change"}}, time.Hour)
	require.NoError(t, err)
}
