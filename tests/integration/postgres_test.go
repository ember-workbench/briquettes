//go:build integration

package integration

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	actordb "github.com/ember-workbench/briquettes/internal/actors/postgres"
	"github.com/ember-workbench/briquettes/internal/agents"
	agentdb "github.com/ember-workbench/briquettes/internal/agents/postgres"
	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/conversations"
	chatadapter "github.com/ember-workbench/briquettes/internal/conversations/kagent"
	"github.com/ember-workbench/briquettes/internal/delegations"
	delegateadapter "github.com/ember-workbench/briquettes/internal/delegations/kagent"
	delegationdb "github.com/ember-workbench/briquettes/internal/delegations/postgres"
	jobdb "github.com/ember-workbench/briquettes/internal/jobs/postgres"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/mcpserver"
	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/internal/sandboxes"
	sandboxadapter "github.com/ember-workbench/briquettes/internal/sandboxes/kagent"
	sandboxdb "github.com/ember-workbench/briquettes/internal/sandboxes/postgres"
	"github.com/ember-workbench/briquettes/internal/workitems"
	itemadapter "github.com/ember-workbench/briquettes/internal/workitems/kagent"
	itemdb "github.com/ember-workbench/briquettes/internal/workitems/postgres"
)

// Start the shared container only for tests that request a database.
var postgresContainer *tcpostgres.PostgresContainer
var startPostgres = sync.OnceValues(func() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	pg, err := tcpostgres.Run(ctx, "postgres:17", tcpostgres.BasicWaitStrategies())
	postgresContainer = pg
	if err != nil {
		return "", err
	}
	return pg.ConnectionString(ctx, "sslmode=disable")
})

func TestMain(m *testing.M) {
	code := m.Run()
	if postgresContainer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		if err := postgresContainer.Terminate(ctx); err != nil {
			fmt.Fprintln(os.Stderr, err)
			code = 1
		}
		cancel()
	}
	os.Exit(code)
}

func testDatabase(t *testing.T) string {
	t.Helper()
	ctx := t.Context()
	postgresURL, err := startPostgres()
	require.NoError(t, err)
	admin, err := pgx.Connect(ctx, postgresURL)
	require.NoError(t, err)
	name := "test_" + uuid.NewString()
	quoted := pgx.Identifier{name}.Sanitize()
	_, err = admin.Exec(ctx, "CREATE DATABASE "+quoted)
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_, err := admin.Exec(ctx, "DROP DATABASE "+quoted)
		require.NoError(t, admin.Close(ctx))
		require.NoError(t, err)
	})
	uri, err := url.Parse(postgresURL)
	require.NoError(t, err)
	uri.Path = "/" + name
	return uri.String()
}

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	address := testDatabase(t)
	require.NoError(t, postgres.Migrate(t.Context(), address))
	pool, err := postgres.Connect(t.Context(), address)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return pool
}

type testApp struct {
	Config       *config.Config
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
	messaging delegations.Client
	notices   conversations.DeliveryClient
	runtime   sandboxes.Runtime
	tools     sandboxes.Tools
}

func testAdapters(remote *kagent.Connections) adapters {
	const namespace = "briquettes"
	return adapters{
		sessions:  itemadapter.NewSessions(namespace, remote.Sessions()),
		messaging: delegateadapter.NewMessaging(namespace, remote.A2A()),
		notices:   chatadapter.NewDelivery(remote.A2A()),
		runtime:   sandboxadapter.NewRuntime(namespace, remote.Sandboxes()),
		tools:     sandboxadapter.NewTools(remote.Sandboxes()),
	}
}

func fixtureAgentID(name string) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte(config.DefaultNamespace+"/"+name))
}

func seedRoster(t *testing.T, pool *pgxpool.Pool, cfg *config.Config) {
	t.Helper()
	catalogue := agents.NewService(config.DefaultNamespace, agentdb.NewRepository(pool), postgres.NewTransactions(pool))
	seed := func(name string) {
		t.Helper()
		id := fixtureAgentID(name)
		require.NoError(t, catalogue.ApplyAgent(t.Context(), name, &agents.Agent{ID: agents.ID(id), HarnessName: "runtime"}))
	}
	for _, team := range cfg.Teams {
		seed(team.Foreman)
		for name := range team.Experts {
			seed(name)
		}
	}
}

func poolWithRoster(t *testing.T, cfg *config.Config) *pgxpool.Pool {
	t.Helper()
	pool := testPool(t)
	seedRoster(t, pool, cfg)
	return pool
}

func newService(t *testing.T, pool *pgxpool.Pool, cfg *config.Config, clients adapters) (*testApp, *jobdb.Queue) {
	t.Helper()
	transactions := postgres.NewTransactions(pool)
	workers := jobdb.NewQueue(pool)
	locks := jobdb.NewLocks(pool)
	actors := actordb.NewActorRepository(pool)
	workQueries := itemdb.NewQueries(pool)
	store := sandboxdb.NewRepository(pool)
	items := itemdb.NewRepository(pool)
	require.NoError(t, items.CheckSchema(t.Context()))
	delegationStore := delegationdb.NewRepository(pool)
	boxes := sandboxes.NewService(sandboxes.Dependencies{
		Transactions: transactions, Queue: workers, Teams: workQueries,
		Client: clients.runtime, Tools: clients.tools, Repository: store,
	})
	service := workitems.NewService(workitems.Dependencies{
		Namespace: config.DefaultNamespace, Catalogue: agentdb.NewQueries(pool),
		Transactions: transactions, Queue: workers, Actors: actors, Sandboxes: boxes,
		Config: cfg, Client: clients.sessions, Repository: items,
	})
	delegates := delegations.NewService(delegations.Dependencies{
		DecodeResponseWebhook: delegateadapter.DecodeResponseWebhook,
		Binder:                service,
		Transactions:          transactions, Queue: workers, Teams: workQueries,
		Client: clients.messaging, Sessions: clients.sessions, Repository: delegationStore, Locks: locks,
	})

	worker := sandboxes.NewWorker(sandboxes.WorkerDependencies{
		Transactions: transactions, Queue: workers,
		Client: clients.runtime, Repository: store, Locks: locks,
	})
	delivery := conversations.NewDelivery(conversations.DeliveryDependencies{Client: clients.notices, Assignments: workQueries, Experts: delegates, Sandboxes: boxes, Locks: locks})
	err := workers.Configure(jobdb.Handlers{
		ProcessExpertResponseEvent: delegates.ProcessExpertResponseEvent,
		Dispatch:                   delegates.Dispatch, NotifyForeman: delivery.NotifyForeman,
		PrepareSandbox: worker.PrepareSandbox, DeleteSandbox: worker.DeleteSandbox,
		CancelConversations: delivery.CancelConversations,
	}, sandboxes.WorkerTimeout)
	require.NoError(t, err)
	return &testApp{Config: cfg, Transactions: transactions, Queue: workers, Repository: items, Delegations: delegationStore, Queries: workQueries, Service: service, Experts: delegates, Sandboxes: boxes, SandboxStore: store}, workers
}

func startService(t *testing.T, pool *pgxpool.Pool, cfg *config.Config, remote *kagent.Connections) *testApp {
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

// Starting replicas can enter the init container together on an empty database.
func TestConcurrentReplicaMigrations(t *testing.T) {
	address := testDatabase(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	var results [3]error
	var replicas sync.WaitGroup
	start := make(chan struct{})
	for i := range results {
		replicas.Go(func() {
			<-start
			results[i] = postgres.Migrate(ctx, address)
		})
	}
	close(start)
	replicas.Wait()
	for _, err := range results {
		require.NoError(t, err)
	}
	pool, err := postgres.Connect(ctx, address)
	require.NoError(t, err)
	defer pool.Close()
	_, err = pool.Exec(ctx, "SELECT work_items.id, river_job.id FROM work_items CROSS JOIN river_job LIMIT 0")
	require.NoError(t, err)
}

type messageResponse struct {
	DelegationID string `json:"delegation_id"`
}

func (a *testApp) createAndRead(ctx context.Context, r workitems.CreateRequest) (workitems.Detail, error) {
	id, err := a.CreateWorkItem(ctx, r)
	if err != nil {
		return workitems.Detail{}, err
	}
	return a.GetWorkItem(ctx, id)
}
