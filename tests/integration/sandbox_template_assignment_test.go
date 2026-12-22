//go:build integration

package integration

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/agents"
	agentdb "github.com/ember-workbench/briquettes/internal/agents/postgres"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/internal/repositories"
	repodb "github.com/ember-workbench/briquettes/internal/repositories/postgres"
	teamdb "github.com/ember-workbench/briquettes/internal/teams/postgres"
	"github.com/ember-workbench/briquettes/tests/fixtures/postgrestest"
)

func TestSandboxTemplateAssignmentRetainsIdentity(t *testing.T) {
	ctx := t.Context()
	pool := postgrestest.Pool(t)
	tx := postgres.NewTransactions(pool)
	catalogue := agents.NewService(config.DefaultNamespace, agentdb.NewRepository(pool), tx)
	queries := agentdb.NewQueries(pool)
	store := repodb.New(pool, config.DefaultNamespace)
	service := repositories.NewService(store, teamdb.New(pool), tx)
	source := fixtureSource{{ID: "101", Name: "example/project", URL: "https://github.com/example/project.git", DefaultBranch: "main"}, {ID: "102", Name: "example/other", URL: "https://github.com/example/other.git", DefaultBranch: "main"}}
	sync := repositories.NewSynchronizer(source, store, tx)
	require.NoError(t, sync.Sync(ctx))
	id := uuid.New()
	require.NoError(t, catalogue.ApplySandboxTemplate(ctx, "development", &agents.SandboxTemplate{ID: id, Readiness: agents.Ready}))
	listed, err := queries.ListSandboxTemplates(ctx, config.DefaultNamespace)
	require.NoError(t, err)
	require.Equal(t, []agents.SandboxTemplateSummary{{ID: id, Name: "development", Readiness: agents.Ready}}, listed)
	require.NoError(t, service.Assign(ctx, "101", repositories.Assignment{SandboxTemplateID: &id}, 1))
	require.NoError(t, service.Assign(ctx, "102", repositories.Assignment{SandboxTemplateID: &id}, 1))
	require.NoError(t, sync.Sync(ctx))
	replacement := uuid.New()
	require.NoError(t, catalogue.ApplySandboxTemplate(ctx, "development", &agents.SandboxTemplate{ID: replacement, Readiness: agents.Pending}))
	repo, err := service.Get(ctx, "101")
	require.NoError(t, err)
	require.Equal(t, &id, repo.SandboxTemplateID)
	require.True(t, repo.SandboxTemplateArchived)
	require.ErrorIs(t, service.Assign(ctx, "101", repositories.Assignment{SandboxTemplateID: &replacement}, 1), apperr.ErrConflict)
	require.NoError(t, service.Assign(ctx, "101", repositories.Assignment{SandboxTemplateID: &replacement}, 2))
	require.ErrorIs(t, service.Assign(ctx, "101", repositories.Assignment{SandboxTemplateID: &id}, 3), apperr.ErrConflict)
	other, err := service.Get(ctx, "102")
	require.NoError(t, err)
	require.Equal(t, &id, other.SandboxTemplateID)
	require.True(t, other.SandboxTemplateArchived)
}
