package repositories

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/api"
	"github.com/ember-workbench/briquettes/internal/api/database/migrations"
	"github.com/ember-workbench/briquettes/internal/api/handlers/rest"
	eventrepo "github.com/ember-workbench/briquettes/internal/api/repositories/events"
	executionrepo "github.com/ember-workbench/briquettes/internal/api/repositories/executions"
	catalogservice "github.com/ember-workbench/briquettes/internal/api/services/catalog"
	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	"github.com/ember-workbench/briquettes/internal/events"
	workflowcatalog "github.com/ember-workbench/briquettes/internal/workflows/catalog"
	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

// Discovery must not repeat repositories or omit runs when multiple executions exist.
func TestRepositoryDiscoveryAndJobTimes(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	for i, repository := range []string{"https://github.com/a/z.git", "", "https://github.com/a/b.git", "https://github.com/a/b.git"} {
		id := string(rune('a' + i))
		planRepository := repository
		if planRepository == "" {
			planRepository = "configured"
		}
		seedRun(t, executionrepo.New(pool), id, planRepository)
		_, err := pool.Exec(ctx, `UPDATE executions SET repository=@repository,state=@state WHERE id=@id`, pgx.StrictNamedArgs{"id": id, "repository": repository, "state": "running"})
		require.NoError(t, err)
	}
	queries := executionapp.NewQueries(executionrepo.New(pool), testRegistry(t), nil)
	first := time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC)
	second := first.Add(time.Hour)
	for _, e := range []events.TemporalExecution{{ID: "e1", ExecutionID: "a", StartedAt: &first, ClosedAt: &second}, {ID: "e2", ExecutionID: "a", StartedAt: &second}} {
		body, err := json.Marshal(e)
		require.NoError(t, err)
		_, err = pool.Exec(ctx, `INSERT INTO temporal_executions(id,execution_id,body) VALUES(@id,@job,@body)`, pgx.StrictNamedArgs{"id": e.ID, "job": e.ExecutionID, "body": body})
		require.NoError(t, err)
	}
	executions, err := queries.Executions(ctx, executionmodel.Filter{Limit: 100})
	require.NoError(t, err)
	require.Len(t, executions.Items, 4)
	require.Equal(t, "a", executions.Items[0].ID)
	require.True(t, first.Equal(*executions.Items[0].StartedAt))
	require.Nil(t, executions.Items[0].ClosedAt)
	require.Nil(t, executions.Items[1].StartedAt)
	detail, err := queries.Detail(ctx, "a")
	require.NoError(t, err)
	require.Equal(t, executions.Items[0].StartedAt, detail.Execution.StartedAt)
	closed := second.Add(time.Hour)
	body, err := json.Marshal(events.TemporalExecution{ID: "e2", ExecutionID: "a", StartedAt: &second, ClosedAt: &closed})
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE temporal_executions SET body=@body WHERE id=@id`, pgx.StrictNamedArgs{"id": "e2", "body": body})
	require.NoError(t, err)
	job, err := executionrepo.New(pool).Execution(ctx, "a")
	require.NoError(t, err)
	require.True(t, closed.Equal(*job.ClosedAt))

	// Exercise the generated wire contract without a browser/service credential.
	catalog, err := workflowcatalog.Load("../../../tests/integration/config/factory.yaml", "../../../tests/integration/config/workflow-templates", testRegistry(t))
	require.NoError(t, err)
	server := httptest.NewServer(api.NewHandler(nil, api.Config{Executions: queries, Catalog: catalogservice.New(catalog), Events: &rest.EventsConfig{Queries: events.NewQueries(eventrepo.New(pool))}}))
	defer server.Close()
	client, err := wire.NewClientWithResponses(server.URL)
	require.NoError(t, err)
	repositoryResponse, err := client.ListRepositoriesWithResponse(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, 200, repositoryResponse.StatusCode())
	var repositoryIDs []string
	for _, repository := range repositoryResponse.JSON200.Items {
		repositoryIDs = append(repositoryIDs, repository.Id)
	}
	require.Equal(t, []string{"project", "unused"}, repositoryIDs, "catalog selection comes from config even with unrelated history rows")
	jobResponse, err := client.ListExecutionsWithResponse(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, 200, jobResponse.StatusCode())
	require.Len(t, jobResponse.JSON200.Items, 4)
	require.True(t, first.Equal(*jobResponse.JSON200.Items[0].StartedAt))
	require.True(t, closed.Equal(*jobResponse.JSON200.Items[0].ClosedAt))
}
