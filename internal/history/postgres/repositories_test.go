package postgres

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/ember-workbench/briquettes/internal/api"
	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/migrations"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
	"github.com/stretchr/testify/require"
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
		seedRun(t, New(pool), id, planRepository)
		_, err := pool.Exec(ctx, `UPDATE runs SET repository=@repository,state=@state WHERE id=@id`, pgx.StrictNamedArgs{"id": id, "repository": repository, "state": "running"})
		require.NoError(t, err)
	}
	queries := history.NewQueries(New(pool))
	page, err := queries.Repositories(ctx, history.RepositoryFilter{Limit: 1})
	require.NoError(t, err)
	require.Equal(t, []string{"https://github.com/a/b.git"}, page.Items)
	require.Equal(t, "https://github.com/a/b.git", page.NextCursor)
	last, err := queries.Repositories(ctx, history.RepositoryFilter{After: page.NextCursor, Limit: 1})
	require.NoError(t, err)
	require.Equal(t, []string{"https://github.com/a/z.git"}, last.Items)
	require.Empty(t, last.NextCursor)
	for _, filter := range []history.RepositoryFilter{{Limit: -1}, {Limit: 501}, {After: strings.Repeat("x", 4097)}} {
		_, err := queries.Repositories(ctx, filter)
		require.ErrorIs(t, err, history.ErrInvalid)
	}
	first := time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC)
	second := first.Add(time.Hour)
	for _, e := range []history.Execution{{ID: "e1", RunID: "a", StartedAt: &first, ClosedAt: &second}, {ID: "e2", RunID: "a", StartedAt: &second}} {
		body, err := json.Marshal(e)
		require.NoError(t, err)
		_, err = pool.Exec(ctx, `INSERT INTO executions(id,run_id,body) VALUES(@id,@job,@body)`, pgx.StrictNamedArgs{"id": e.ID, "job": e.RunID, "body": body})
		require.NoError(t, err)
	}
	runs, err := queries.Runs(ctx, history.RunFilter{Limit: 100})
	require.NoError(t, err)
	require.Len(t, runs.Items, 4)
	require.Equal(t, "a", runs.Items[0].ID)
	require.True(t, first.Equal(*runs.Items[0].StartedAt))
	require.Nil(t, runs.Items[0].ClosedAt)
	require.Nil(t, runs.Items[1].StartedAt)
	detail, err := queries.History(ctx, "a")
	require.NoError(t, err)
	require.Equal(t, runs.Items[0].StartedAt, detail.Run.StartedAt)
	closed := second.Add(time.Hour)
	body, err := json.Marshal(history.Execution{ID: "e2", RunID: "a", StartedAt: &second, ClosedAt: &closed})
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE executions SET body=@body WHERE id=@id`, pgx.StrictNamedArgs{"id": "e2", "body": body})
	require.NoError(t, err)
	job, err := New(pool).Run(ctx, "a")
	require.NoError(t, err)
	require.True(t, closed.Equal(*job.ClosedAt))

	// Exercise the generated wire contract without a browser/service credential.
	catalog, err := definition.LoadCatalog("../../../tests/integration/config/factory.yaml", "../../../tests/integration/config/workflow-templates")
	require.NoError(t, err)
	server := httptest.NewServer(api.NewHandler(nil, api.Config{Catalog: catalog, History: &api.HistoryConfig{Queries: queries}}))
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
	jobResponse, err := client.ListRunsWithResponse(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, 200, jobResponse.StatusCode())
	require.Len(t, jobResponse.JSON200.Items, 4)
	require.True(t, first.Equal(*jobResponse.JSON200.Items[0].StartedAt))
	require.True(t, closed.Equal(*jobResponse.JSON200.Items[0].ClosedAt))
}
