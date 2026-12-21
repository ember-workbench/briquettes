// Command api hosts Briquettes's HTTP endpoints and its PostgreSQL workers in one process.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/alexedwards/scs/pgxstore"

	actordb "github.com/ember-workbench/briquettes/internal/actors/postgres"
	agentdb "github.com/ember-workbench/briquettes/internal/agents/postgres"
	authdb "github.com/ember-workbench/briquettes/internal/auth/github/postgres"
	kagentauth "github.com/ember-workbench/briquettes/internal/auth/kagent"
	"github.com/ember-workbench/briquettes/internal/auth/signedtoken"
	"github.com/ember-workbench/briquettes/internal/buildinfo"
	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/conversations"
	chatadapter "github.com/ember-workbench/briquettes/internal/conversations/kagent"
	"github.com/ember-workbench/briquettes/internal/delegations"
	delegateadapter "github.com/ember-workbench/briquettes/internal/delegations/kagent"
	delegationdb "github.com/ember-workbench/briquettes/internal/delegations/postgres"
	jobdb "github.com/ember-workbench/briquettes/internal/jobs/postgres"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/mcpserver"
	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/internal/repositories"
	repogithub "github.com/ember-workbench/briquettes/internal/repositories/github"
	repodb "github.com/ember-workbench/briquettes/internal/repositories/postgres"
	"github.com/ember-workbench/briquettes/internal/sandboxes"
	sandboxadapter "github.com/ember-workbench/briquettes/internal/sandboxes/kagent"
	sandboxdb "github.com/ember-workbench/briquettes/internal/sandboxes/postgres"
	"github.com/ember-workbench/briquettes/internal/server"
	"github.com/ember-workbench/briquettes/internal/teams"
	teamdb "github.com/ember-workbench/briquettes/internal/teams/postgres"
	"github.com/ember-workbench/briquettes/internal/webui"
	"github.com/ember-workbench/briquettes/internal/workitems"
	itemadapter "github.com/ember-workbench/briquettes/internal/workitems/kagent"
	itemdb "github.com/ember-workbench/briquettes/internal/workitems/postgres"
)

const (
	envDatabase       = "BRIQUETTES_DATABASE_URL"
	migrateCommand    = "migrate"
	controllerCommand = "controller"
	serviceName       = "briquettes"
	listenNetwork     = "tcp"
	logAddress        = "address"
	logVersion        = "version"
	logRevision       = "revision"

	shutdownTimeout       = 5 * time.Second
	headerTimeout         = 5 * time.Second
	defaultListenAddress  = ":8000"
	defaultMachineAddress = ":8001"
	defaultConfigPath     = "config/briquettes.yaml"
	envConfig             = "BRIQUETTES_CONFIG"
	envNamespace          = "BRIQUETTES_NAMESPACE"
	envListen             = "BRIQUETTES_LISTEN_ADDRESS"
	envMachineListen      = "BRIQUETTES_MACHINE_LISTEN_ADDRESS"
	envKagent             = "KAGENT_URL"
	envWebhookBase        = "BRIQUETTES_WEBHOOK_BASE_URL"
)

func main() {
	logging.Configure(os.Stdout, serviceName)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx); err != nil {
		slog.ErrorContext(ctx, "Briquettes stopped", logging.Error, err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	url := os.Getenv(envDatabase)
	if url == "" {
		return fmt.Errorf("%s is required", envDatabase)
	}
	if len(os.Args) > 1 {
		if len(os.Args) == 2 && os.Args[1] == migrateCommand {
			return postgres.Migrate(ctx, url)
		}
		if len(os.Args) == 2 && os.Args[1] == controllerCommand {
			return runController(ctx, url)
		}
		return errors.New("usage: briquettes [migrate|controller]")
	}
	namespace := setting(envNamespace, config.DefaultNamespace)
	if !config.ValidNamespace(namespace) {
		return fmt.Errorf("invalid deployment namespace in %s", envNamespace)
	}
	file, err := os.Open(setting(envConfig, defaultConfigPath))
	if err != nil {
		return err
	}
	cfg, loadErr := config.Load(file)
	closeErr := file.Close()
	if err := errors.Join(loadErr, closeErr); err != nil {
		return err
	}
	pool, err := postgres.Connect(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	actors := actordb.NewActorRepository(pool)
	sessionStore := pgxstore.New(pool)
	defer sessionStore.StopCleanup()
	renewalStore := authdb.NewRenewalStore(pool, sessionStore)
	if err := renewalStore.CheckSchema(ctx); err != nil {
		return fmt.Errorf("check browser session schema (run briquettes migrate): %w", err)
	}
	browser, err := browserAuthentication(actors.RecordLogin, sessionStore, renewalStore)
	if err != nil {
		return fmt.Errorf("configure browser authentication: %w", err)
	}
	webhooks, err := machineWebhooks(os.Getenv(envWebhookBase), browser.Origin())
	if err != nil {
		return err
	}
	actorVerifier, err := machineVerifier(envActorIssuer, envActorCA, actorJWKSPath, signedtoken.ES256, signedtoken.RS256)
	if err != nil {
		return err
	}
	callbackVerifier, err := machineVerifier(envCallbackIssuer, envCallbackCA, callbackJWKSPath, signedtoken.EdDSA)
	if err != nil {
		return err
	}
	controllerRoots, err := trustedRoots(envCallbackCA)
	if err != nil {
		return err
	}
	directory, err := kagentauth.NewAgentDirectory(os.Getenv(envCallbackIssuer), namespace, controllerRoots)
	if err != nil {
		return fmt.Errorf("configure kagent identity lookup: %w", err)
	}
	defer directory.Close()
	connections, err := kagent.NewConnections(os.Getenv(envKagent))
	if err != nil {
		return fmt.Errorf("%s: %w", envKagent, err)
	}
	defer connections.Close()
	sessions := itemadapter.NewSessions(namespace, connections.Sessions())
	messaging := delegateadapter.NewMessaging(namespace, connections.A2A())
	reader := chatadapter.NewReader(connections.Sessions(), connections.A2A())
	notices := chatadapter.NewDelivery(connections.A2A())
	runtime := sandboxadapter.NewRuntime(namespace, connections.Sandboxes())
	tools := sandboxadapter.NewTools(connections.Sandboxes())
	transactions := postgres.NewTransactions(pool)
	workers := jobdb.NewQueue(pool)
	workQueries := itemdb.NewQueries(pool)
	sandboxStore := sandboxdb.NewRepository(pool)
	items := itemdb.NewRepository(pool)
	if err := items.CheckSchema(ctx); err != nil {
		return fmt.Errorf("check schema (run briquettes migrate): %w", err)
	}
	delegationStore := delegationdb.NewRepository(pool)
	locks := jobdb.NewLocks(pool)
	discovered := repodb.New(pool)
	teamStore := teamdb.New(pool)
	teamService := teams.New(teamStore, agentdb.NewQueries(pool), transactions, namespace)
	repositoryService := repositories.NewService(discovered, teamStore, transactions)
	selection := workitems.NewResolver(repositoryService, teamService, teamStore, cfg.SandboxTemplate)
	githubRepos := repogithub.New(setting("BRIQUETTES_GITHUB_INSTALLATION_TOKEN_FILE", "/app/github/token"))
	syncer := repositories.NewSynchronizer(githubRepos, discovered, transactions)
	boxes := sandboxes.NewService(sandboxes.Dependencies{
		Transactions: transactions, Queue: workers, Teams: workQueries,
		Client: runtime, Tools: tools, Repository: sandboxStore,
	})
	workService := workitems.NewService(workitems.Dependencies{
		Configuration: selection,
		Transactions:  transactions, Queue: workers, Actors: actors, Sandboxes: boxes,
		Client: sessions, Repository: items,
	})
	delegates := delegations.NewService(delegations.Dependencies{
		DecodeResponseWebhook: delegateadapter.DecodeResponseWebhook,
		Binder:                workService,
		Transactions:          transactions, Queue: workers, Teams: workQueries,
		Client: messaging, Sessions: sessions, Repository: delegationStore, Locks: locks, WebhookURL: webhooks.URL,
	})

	sandboxWorker := sandboxes.NewWorker(sandboxes.WorkerDependencies{
		Transactions: transactions, Queue: workers,
		Client: runtime, Repository: sandboxStore, Locks: locks, Repositories: githubRepos,
	})
	delivery := conversations.NewDelivery(conversations.DeliveryDependencies{Client: notices, Assignments: workQueries, Experts: delegates, Sandboxes: boxes, Locks: locks})
	err = workers.Configure(jobdb.Handlers{
		SyncRepositories:           syncer.Sync,
		ProcessExpertResponseEvent: delegates.ProcessExpertResponseEvent,
		Dispatch:                   delegates.Dispatch,
		NotifyForeman:              delivery.NotifyForeman,
		PrepareSandbox:             sandboxWorker.PrepareSandbox,
		DeleteSandbox:              sandboxWorker.DeleteSandbox,
		CancelConversations:        delivery.CancelConversations,
	}, sandboxes.WorkerTimeout)
	if err != nil {
		return err
	}

	if err = workers.Start(context.WithoutCancel(ctx)); err != nil {
		return err
	}
	defer func() {
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer cancel()
		if err := workers.Stop(shutdown); err != nil {
			slog.ErrorContext(ctx, "stop workers", logging.Error, err)
		}
	}()
	chats := conversations.NewService(reader, workQueries)
	agent := server.NewAgentHandler(chatadapter.NewTaskGateway(connections.A2A(), chats))
	handler, err := server.New(
		nil,
		server.Options{
			Catalog: repositoryService, Teams: teamService, Commands: workService, Queries: workQueries,
			AgentProfiles: agentdb.NewQueries(pool), Namespace: namespace,
			Agent:         agent,
			Conversations: chats,
			UI:            webui.New(os.DirFS(webui.DefaultDirectory)),
			Browser:       browser,
			Surface:       server.BrowserSurface,
		},
	)
	if err != nil {
		return err
	}
	machine, err := server.New(mcpserver.New(mcpserver.Services{Catalog: repositoryService, Commands: workService, Queries: workQueries, Experts: delegates, Sandboxes: boxes},
		kagentauth.ActorAuthentication(actorVerifier, setting(envActorAudience, defaultActorAudience), directory)), server.Options{
		Surface: server.MachineSurface, Responses: delegates,
		Callback: kagentauth.NewCallbackAuthentication(callbackVerifier, webhooks.URL),
	})
	if err != nil {
		return err
	}
	httpServer := &http.Server{Addr: setting(envListen, defaultListenAddress), Handler: handler, ReadHeaderTimeout: headerTimeout}
	machineServer := &http.Server{Addr: setting(envMachineListen, defaultMachineAddress), Handler: machine, ReadHeaderTimeout: headerTimeout}
	listener, err := net.Listen(listenNetwork, httpServer.Addr)
	if err != nil {
		return err
	}
	machineListener, err := net.Listen(listenNetwork, machineServer.Addr)
	if err != nil {
		return errors.Join(err, listener.Close())
	}
	build := buildinfo.Current()
	slog.InfoContext(ctx, "Briquettes started", logAddress, listener.Addr().String(), logVersion, build.Version, logRevision, build.Revision)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	finished := make(chan error, 2)
	go func() { finished <- serve(ctx, httpServer, listener) }()
	go func() { finished <- serve(ctx, machineServer, machineListener) }()
	err = <-finished
	cancel()
	return errors.Join(err, <-finished)
}

func serve(ctx context.Context, s *http.Server, listener net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.BaseContext = func(net.Listener) context.Context { return ctx }
	stopped := make(chan error, 1)
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer cancel()
		err := s.Shutdown(shutdown)
		if err != nil {
			err = errors.Join(err, s.Close())
		}
		stopped <- err
	}()
	err := s.Serve(listener)
	cancel()
	shutdownErr := <-stopped
	if errors.Is(err, http.ErrServerClosed) {
		return shutdownErr
	}
	return errors.Join(err, shutdownErr)
}

func setting(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
