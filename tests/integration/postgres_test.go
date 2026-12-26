//go:build integration

package integration

import (
	"context"
	"errors"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	actordb "github.com/ember-workbench/briquettes/internal/actors/postgres"
	"github.com/ember-workbench/briquettes/internal/agents"
	agentdb "github.com/ember-workbench/briquettes/internal/agents/postgres"
	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/conversations"
	chatadapter "github.com/ember-workbench/briquettes/internal/conversations/kagent"
	"github.com/ember-workbench/briquettes/internal/delegations"
	delegateadapter "github.com/ember-workbench/briquettes/internal/delegations/kagent"
	delegationdb "github.com/ember-workbench/briquettes/internal/delegations/postgres"
	"github.com/ember-workbench/briquettes/internal/jobs"
	jobdb "github.com/ember-workbench/briquettes/internal/jobs/postgres"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/mcpserver"
	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/internal/repositories"
	repodb "github.com/ember-workbench/briquettes/internal/repositories/postgres"
	"github.com/ember-workbench/briquettes/internal/sandboxes"
	sandboxadapter "github.com/ember-workbench/briquettes/internal/sandboxes/kagent"
	sandboxdb "github.com/ember-workbench/briquettes/internal/sandboxes/postgres"
	"github.com/ember-workbench/briquettes/internal/teams"
	teamdb "github.com/ember-workbench/briquettes/internal/teams/postgres"
	"github.com/ember-workbench/briquettes/internal/workitems"
	itemadapter "github.com/ember-workbench/briquettes/internal/workitems/kagent"
	itemdb "github.com/ember-workbench/briquettes/internal/workitems/postgres"
	"github.com/ember-workbench/briquettes/tests/fixtures/postgrestest"
)

func TestMain(m *testing.M) { postgrestest.Run(m) }

type testApp struct {
	Config       *repositories.Service
	Teams        *teams.Service
	RepoLookup   sandboxes.RepositoryResolver
	Transactions *postgres.Transactions
	Queue        *jobdb.Queue
	Repository   workitems.Repository
	Delegations  delegations.Repository
	*workitems.Service
	*itemdb.Queries
	Experts      *delegations.Service
	Sandboxes    *sandboxes.Service
	SandboxStore sandboxes.Checkpoints
}

func (a *testApp) tools() mcpserver.Services {
	return mcpserver.Services{Catalog: a.Config, Queries: a.Queries, Commands: a.Service, Experts: a.Experts, Sandboxes: a.Sandboxes}
}

type adapters struct {
	sessions  workitems.Client
	opening   workitems.OpeningSender
	messaging delegations.Client
	notices   conversations.DeliveryClient
	runtime   sandboxes.Runtime
	tools     sandboxes.Tools
}

type acceptedOpening struct{}

func (acceptedOpening) SendOpening(context.Context, workitems.OpeningMessage) error { return nil }

func testAdapters(remote *kagent.Connections) adapters {
	const namespace = "briquettes"
	return adapters{
		sessions:  itemadapter.NewSessions(namespace, remote.Sessions()),
		opening:   acceptedOpening{},
		messaging: delegateadapter.NewMessaging(namespace, remote.A2A()),
		notices:   chatadapter.NewDelivery(remote.A2A()),
		runtime:   sandboxadapter.NewRuntime(namespace, remote.Sandboxes()),
		tools:     sandboxadapter.NewTools(remote.Sandboxes()),
	}
}

func fixtureAgentID(name string) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte(config.DefaultNamespace+"/"+name))
}

func seedRoster(t *testing.T, pool *pgxpool.Pool, cfg *testConfiguration) {
	t.Helper()
	catalogue := agents.NewService(config.DefaultNamespace, agentdb.NewRepository(pool), postgres.NewTransactions(pool))
	seed := func(name, description string) {
		t.Helper()
		id := fixtureAgentID(name)
		require.NoError(t, catalogue.ApplyTemplate(t.Context(), name, &agents.AgentTemplate{ID: uuid.NewSHA1(uuid.NameSpaceURL, []byte("template/"+name)), Description: description, MCP: []agents.MCPBinding{{Namespace: config.DefaultNamespace, GroupKind: "RemoteMCPServer", Name: "briquettes", Tools: []string{}}}}))
		require.NoError(t, catalogue.ApplyAgent(t.Context(), name, &agents.Agent{ID: agents.ID(id), HarnessName: "runtime", TemplateName: name}))
	}
	for _, team := range cfg.Teams {
		seed(team.Foreman, "Coordinate work.")
		for name, expert := range team.Experts {
			seed(name, expert.Description)
		}
	}
}

func poolWithRoster(t *testing.T, cfg *testConfiguration) *pgxpool.Pool {
	t.Helper()
	pool := postgrestest.Pool(t)
	seedRoster(t, pool, cfg)
	return pool
}

type testConfiguration struct {
	Teams        map[string]testTeam
	Repositories map[string]testRepository
}
type testExpert struct{ Description string }
type testTeam struct {
	Name, Foreman string
	Experts       map[string]testExpert
}
type testRepository struct{ URL, Team, Sandbox string }

type fixtureSource []repositories.Repository

func (f fixtureSource) List(context.Context) ([]repositories.Repository, error) { return f, nil }

type fixtureLookup struct{ catalogue *repositories.Service }

func (f fixtureLookup) Resolve(ctx context.Context, id string) (repositories.Repository, error) {
	return f.catalogue.Get(ctx, id)
}

func seedConfiguration(t *testing.T, pool *pgxpool.Pool, cfg *testConfiguration) (*repositories.Service, *teams.Service, *teamdb.Repository) {
	t.Helper()
	ctx := t.Context()
	tx := postgres.NewTransactions(pool)
	teamStore := teamdb.New(pool)
	teamService := teams.New(teamStore, agentdb.NewQueries(pool), tx, config.DefaultNamespace)
	store := repodb.New(pool, config.DefaultNamespace)
	service := repositories.NewService(store, teamStore, tx)
	list, err := teamStore.List(ctx)
	require.NoError(t, err)
	catalogue, err := agentdb.NewQueries(pool).ListAgents(ctx, config.DefaultNamespace, false)
	require.NoError(t, err)
	ids := map[string]agents.ID{}
	for _, a := range catalogue {
		ids[a.Name] = a.ID
	}
	teamIDs := map[string]uuid.UUID{}
	for key, team := range cfg.Teams {
		if ids[team.Foreman] == (agents.ID{}) {
			continue
		}
		model := teams.Team{Name: team.Name, Foreman: ids[team.Foreman], Experts: []agents.ID{}}
		names := []string{}
		for name := range team.Experts {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if id := ids[name]; id != (agents.ID{}) {
				model.Experts = append(model.Experts, id)
			}
		}
		for _, old := range list {
			if old.Name == team.Name {
				model.ID = old.ID
				model.Version = old.Version
			}
		}
		if model.ID == uuid.Nil {
			model.ID, err = teamService.Create(ctx, model)
		} else {
			err = teamService.Update(ctx, model)
		}
		require.NoError(t, err)
		teamIDs[key] = model.ID
	}
	observed := []repositories.Repository{}
	for id, repo := range cfg.Repositories {
		observed = append(observed, repositories.Repository{ID: id, Name: id, URL: repo.URL, DefaultBranch: "main", Available: true})
	}
	require.NoError(t, repositories.NewSynchronizer(fixtureSource(observed), store, tx).Sync(ctx))
	for id, repo := range cfg.Repositories {
		team := teamIDs[repo.Team]
		if team == uuid.Nil {
			continue
		}
		current, err := store.Get(ctx, id)
		require.NoError(t, err)
		name := repo.Sandbox
		if name == "" {
			name = "development"
		}
		template := uuid.NewSHA1(uuid.NameSpaceURL, []byte("sandbox-template/"+name))
		require.NoError(t, agents.NewService(config.DefaultNamespace, agentdb.NewRepository(pool), tx).ApplySandboxTemplate(ctx, name, &agents.SandboxTemplate{ID: template, Readiness: agents.Ready}))
		require.NoError(t, service.Assign(ctx, id, repositories.Assignment{TeamID: &team, SandboxTemplateID: &template}, current.AssignmentVersion))
	}
	return service, teamService, teamStore
}

func newService(t *testing.T, pool *pgxpool.Pool, cfg *testConfiguration, clients adapters) (*testApp, *jobdb.Queue) {
	t.Helper()
	transactions := postgres.NewTransactions(pool)
	repositoryService, teamService, teamStore := seedConfiguration(t, pool, cfg)
	lookup := fixtureLookup{catalogue: repositoryService}
	workers := jobdb.NewQueue(pool)
	locks := jobdb.NewLocks(pool)
	actors := actordb.NewActorRepository(pool)
	workQueries := itemdb.NewQueries(pool)
	store := sandboxdb.NewRepository(pool, config.DefaultNamespace)
	items := itemdb.NewRepository(pool)
	require.NoError(t, items.CheckSchema(t.Context()))
	delegationStore := delegationdb.NewRepository(pool)
	boxes := sandboxes.NewService(sandboxes.Dependencies{
		Transactions: transactions, Queue: workers, Teams: workQueries,
		Client: clients.runtime, Tools: clients.tools, Repository: store,
	})
	service := workitems.NewService(workitems.Dependencies{
		Configuration: workitems.NewResolver(repositoryService, teamService, teamStore),
		Transactions:  transactions, Queue: workers, Actors: actors, Sandboxes: boxes,
		Client: clients.sessions, Opening: clients.opening, Locks: locks, Repository: items,
	})
	delegates := delegations.NewService(delegations.Dependencies{
		DecodeResponseWebhook: delegateadapter.DecodeResponseWebhook,
		Binder:                service,
		Transactions:          transactions, Queue: workers, Teams: workQueries,
		Client: clients.messaging, Sessions: clients.sessions, Repository: delegationStore, Locks: locks,
	})

	worker := sandboxes.NewWorker(sandboxes.WorkerDependencies{
		Transactions: transactions, Queue: workers,
		Client: clients.runtime, Repository: store, Locks: locks, Repositories: lookup,
	})
	delivery := conversations.NewDelivery(conversations.DeliveryDependencies{Client: clients.notices, Assignments: workQueries, Experts: delegates, Sandboxes: boxes, Locks: locks})
	err := workers.Configure(jobdb.Handlers{
		ProcessExpertResponseEvent: delegates.ProcessExpertResponseEvent,
		Dispatch:                   delegates.Dispatch, NotifyForeman: delivery.NotifyForeman,
		PrepareSandbox: worker.PrepareSandbox, DeleteSandbox: worker.DeleteSandbox,
		CancelConversations: delivery.CancelConversations,
		StartForeman:        service.StartForeman,
	}, sandboxes.WorkerTimeout)
	require.NoError(t, err)
	return &testApp{Config: repositoryService, Teams: teamService, RepoLookup: lookup, Transactions: transactions, Queue: workers, Repository: items, Delegations: delegationStore, Queries: workQueries, Service: service, Experts: delegates, Sandboxes: boxes, SandboxStore: store}, workers
}

func startService(t *testing.T, pool *pgxpool.Pool, cfg *testConfiguration, remote *kagent.Connections) *testApp {
	t.Helper()
	service, workers := newService(t, pool, cfg, testAdapters(remote))
	require.NoError(t, workers.Start(t.Context()))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		require.NoError(t, workers.Stop(ctx))
	})
	return service
}

type messageResponse struct {
	DelegationID string `json:"delegation_id"`
}

func (a *testApp) createAndRead(ctx context.Context, r workitems.CreateRequest) (workitems.Detail, error) {
	id, err := a.CreateWorkItem(ctx, r)
	if err != nil {
		return workitems.Detail{}, err
	}
	for {
		err := a.StartForeman(ctx, string(id), false)
		if err == nil {
			return a.GetWorkItem(ctx, id)
		}
		var retry jobs.RetryAfter
		if !errors.As(err, &retry) {
			return workitems.Detail{}, err
		}
		select {
		case <-ctx.Done():
			return workitems.Detail{}, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}
