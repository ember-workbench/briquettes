//go:build integration

package integration

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/agents"
	agentdb "github.com/ember-workbench/briquettes/internal/agents/postgres"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/jobs"
	jobdb "github.com/ember-workbench/briquettes/internal/jobs/postgres"
	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/internal/repositories"
	repodb "github.com/ember-workbench/briquettes/internal/repositories/postgres"
	"github.com/ember-workbench/briquettes/internal/server"
	"github.com/ember-workbench/briquettes/internal/teams"
	teamdb "github.com/ember-workbench/briquettes/internal/teams/postgres"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
	"github.com/ember-workbench/briquettes/tests/fixtures/briquetteshttp"
	"github.com/ember-workbench/briquettes/tests/fixtures/postgrestest"
)

type failedScan struct{}

func (failedScan) List(context.Context) ([]repositories.Repository, error) {
	return nil, errors.New("partial scan")
}

func TestRepositoryAssignmentRetainsIdentityAndVersion(t *testing.T) {
	ctx := t.Context()
	pool := postgrestest.Pool(t)
	tx := postgres.NewTransactions(pool)
	agentStore := agents.NewService(config.DefaultNamespace, agentdb.NewRepository(pool), tx)
	id := agents.ID(uuid.New())
	require.NoError(t, agentStore.ApplyAgent(ctx, "lead", &agents.Agent{ID: id, HarnessName: "runtime"}))
	templateID := uuid.New()
	require.NoError(t, agentStore.ApplySandboxTemplate(ctx, "development", &agents.SandboxTemplate{ID: templateID, Readiness: agents.Pending}))
	teamStore := teamdb.New(pool)
	teamService := teams.New(teamStore, agentdb.NewQueries(pool), tx, config.DefaultNamespace)
	repoStore := repodb.New(pool, config.DefaultNamespace)
	repoService := repositories.NewService(repoStore, teamStore, tx)
	list, err := repoService.List(ctx)
	require.NoError(t, err)
	require.Empty(t, list)
	browser, err := server.New(nil, server.Options{Surface: server.BrowserSurface, Browser: briquetteshttp.Browser{}, Commands: &testApp{}, Queries: &testApp{}, Catalog: repoService, Teams: teamService, SandboxTemplates: agentdb.NewQueries(pool), Namespace: config.DefaultNamespace})
	require.NoError(t, err)
	host := httptest.NewServer(briquetteshttp.Combine(browser, http.NotFoundHandler()))
	defer host.Close()
	client, err := briquettesapi.NewClientWithResponses(host.URL)
	require.NoError(t, err)
	templates, err := client.ListSandboxTemplatesWithResponse(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, templates.StatusCode(), string(templates.Body))
	require.Equal(t, []briquettesapi.SandboxTemplate{{ID: templateID, Name: "development", Readiness: "pending"}}, templates.JSON200.SandboxTemplates)
	created, err := client.CreateTeamWithResponse(ctx, nil, briquettesapi.TeamCreation{Name: "Delivery", ForemanID: uuid.UUID(id)})
	require.NoError(t, err)
	require.Equal(t, http.StatusCreated, created.StatusCode(), string(created.Body))
	require.Equal(t, `"1"`, created.HTTPResponse.Header.Get("ETag"))
	teamID := created.JSON201.ID
	team, err := teamService.Get(ctx, teamID)
	require.NoError(t, err)
	require.Equal(t, int64(1), team.Version)
	_, err = teamService.Create(ctx, teams.Team{Name: "Delivery", Foreman: id})
	require.ErrorIs(t, err, apperr.ErrConflict)
	observe := func(items ...repositories.Repository) {
		t.Helper()
		require.NoError(t, repositories.NewSynchronizer(fixtureSource(items), repoStore, tx).Sync(ctx))
	}
	observe(repositories.Repository{ID: "100", Name: "example/old", URL: "https://github.com/example/old.git", DefaultBranch: "main"})
	assigned, err := client.AssignRepositoryWithResponse(ctx, "100", &briquettesapi.AssignRepositoryParams{IfMatch: `"1"`}, briquettesapi.AssignRepositoryJSONRequestBody{TeamID: &teamID, SandboxTemplateID: &templateID})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, assigned.StatusCode(), string(assigned.Body))
	require.Equal(t, `"2"`, assigned.HTTPResponse.Header.Get("ETag"))
	require.Equal(t, templateID, assigned.JSON200.SandboxTemplate.ID)
	require.ErrorIs(t, repoService.Assign(ctx, "100", repositories.Assignment{}, 1), apperr.ErrConflict)
	team.Archived = true
	require.ErrorIs(t, teamService.Update(ctx, team.Team), apperr.ErrConflict)
	observe(repositories.Repository{ID: "100", Name: "example/new", URL: "https://github.com/example/new.git", DefaultBranch: "trunk"}, repositories.Repository{ID: "101", Name: "example/old", URL: "https://github.com/example/old.git", DefaultBranch: "main"})
	renamed, err := repoService.Get(ctx, "100")
	require.NoError(t, err)
	require.Equal(t, "example/new", renamed.Name)
	require.Equal(t, &teamID, renamed.TeamID)
	require.Equal(t, &templateID, renamed.SandboxTemplateID)
	require.Equal(t, int64(2), renamed.AssignmentVersion)
	replacement, err := repoService.Get(ctx, "101")
	require.NoError(t, err)
	require.Nil(t, replacement.TeamID)
	require.Error(t, repositories.NewSynchronizer(failedScan{}, repoStore, tx).Sync(ctx))
	after, err := repoService.Get(ctx, "100")
	require.NoError(t, err)
	require.Equal(t, renamed, after)
	observe()
	after, err = repoService.Get(ctx, "100")
	require.NoError(t, err)
	require.False(t, after.Available)
	require.Equal(t, &teamID, after.TeamID)
	removed, err := client.AssignRepositoryWithResponse(ctx, "100", &briquettesapi.AssignRepositoryParams{IfMatch: `"2"`}, briquettesapi.AssignRepositoryJSONRequestBody{TeamID: nil, SandboxTemplateID: &templateID})
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, removed.StatusCode(), string(removed.Body))
	require.Equal(t, templateID, removed.JSON200.SandboxTemplate.ID)
	require.NoError(t, teamService.Update(ctx, team.Team))
	require.ErrorIs(t, repoService.Assign(ctx, "100", repositories.Assignment{TeamID: &teamID}, 3), apperr.ErrConflict)
	require.ErrorIs(t, teamService.Update(ctx, team.Team), apperr.ErrConflict)
	archived, err := teamService.Get(ctx, teamID)
	require.NoError(t, err)
	archived.Archived = false
	require.NoError(t, teamService.Update(ctx, archived.Team))
	restored, err := teamService.Get(ctx, teamID)
	require.NoError(t, err)
	require.Equal(t, teamID, restored.ID)
	require.Equal(t, id, restored.Foreman)
}

func TestStartupJobSynchronizesRepositories(t *testing.T) {
	ctx := t.Context()
	pool := postgrestest.Pool(t)
	store := repodb.New(pool, config.DefaultNamespace)
	syncer := repositories.NewSynchronizer(fixtureSource{{ID: "42", Name: "example/project", URL: "https://github.com/example/project.git", DefaultBranch: "main"}}, store, postgres.NewTransactions(pool))
	queue := jobdb.NewQueue(pool)
	require.NoError(t, queue.Configure(jobdb.Handlers{
		SyncRepositories:           syncer.Sync,
		ProcessExpertResponseEvent: func(context.Context, jobs.ProcessExpertResponseEvent) error { return nil },
		Dispatch:                   func(context.Context, jobs.Dispatch) error { return nil },
		NotifyForeman:              func(context.Context, jobs.NotifyForeman, time.Time) error { return nil },
		PrepareSandbox:             func(context.Context, string, time.Time) error { return nil },
		DeleteSandbox:              func(context.Context, string) error { return nil },
		CancelConversations:        func(context.Context, string) error { return nil },
	}, time.Minute))
	require.NoError(t, queue.Start(ctx))
	defer func() {
		stop, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		require.NoError(t, queue.Stop(stop))
	}()
	require.Eventually(t, func() bool {
		r, err := store.Get(ctx, "42")
		return err == nil && r.Available && r.Name == "example/project"
	}, 10*time.Second, 50*time.Millisecond)
}
