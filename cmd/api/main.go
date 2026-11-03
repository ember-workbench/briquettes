// api exposes HTTP/A2A ingress and translates job operations into Temporal calls.
// It does not register or execute workflows or activities.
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

	"go.temporal.io/sdk/client"

	"github.com/ember-workbench/briquettes/internal/api"
	temporaladapter "github.com/ember-workbench/briquettes/internal/api/adapters/temporal"
	apidatabase "github.com/ember-workbench/briquettes/internal/api/database"
	"github.com/ember-workbench/briquettes/internal/api/handlers/rest"
	eventrepo "github.com/ember-workbench/briquettes/internal/api/repositories/events"
	executionrepo "github.com/ember-workbench/briquettes/internal/api/repositories/executions"
	catalogservice "github.com/ember-workbench/briquettes/internal/api/services/catalog"
	executionapp "github.com/ember-workbench/briquettes/internal/api/services/executions"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/buildinfo"
	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/temporalconfig"
	workflowcatalog "github.com/ember-workbench/briquettes/internal/workflows/catalog"
)

const httpShutdownTimeout = 5 * time.Second

func main() {
	logging.Configure(os.Stdout, "api")
	if err := run(); err != nil {
		slog.Error("API stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	build := buildinfo.Current()
	slog.InfoContext(ctx, "API build", "version", build.Version, "revision", build.Revision, "modified", build.Modified)
	settings := loadSettings()
	pool, err := apidatabase.Open(ctx, settings.databaseURL)
	if err != nil {
		return err
	}
	if pool == nil {
		return fmt.Errorf("DATABASE_URL is required")
	}
	defer pool.Close()
	registry, err := newStepRegistry()
	if err != nil {
		return err
	}
	catalog, err := workflowcatalog.Load(setting(workflowcatalog.EnvFactoryConfig, workflowcatalog.DefaultFactoryConfig), setting(workflowcatalog.EnvWorkflowTemplateDirectory, workflowcatalog.DefaultWorkflowTemplateDir), registry)
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}
	store, err := artifact.New(setting(artifact.EnvDirectory, artifact.DefaultDirectory))
	if err != nil {
		return err
	}
	deadline, err := time.ParseDuration(setting("EXECUTION_TIMEOUT", executionapp.DefaultExecutionTimeout.String()))
	if err != nil || deadline <= 0 {
		return fmt.Errorf("RUN_EXECUTION_TIMEOUT must be a positive duration")
	}
	temporalOptions := temporalconfig.Options()
	temporalClient, err := client.DialContext(ctx, temporalOptions)
	if err != nil {
		return err
	}
	defer temporalClient.Close()
	var eventsBackend *eventsRuntime
	if pool != nil && settings.apiToken != "" {
		eventsBackend, err = startEvents(ctx, pool, store, temporalClient.WorkflowService(), temporalOptions.Namespace, registry)
		if err != nil {
			return err
		}
	}
	var eventsTransport *rest.EventsConfig
	if eventsBackend != nil {
		defer eventsBackend.Close()
		eventsTransport = eventsBackend.transport
	}
	repository := executionrepo.New(pool)
	queries := repository
	if eventsTransport == nil {
		eventsTransport = &rest.EventsConfig{Queries: events.NewQueries(eventrepo.New(pool))}
	}
	service := &executionapp.Service{Engine: temporaladapter.New(temporalClient, temporalOptions.Namespace), Catalog: catalog, ExecutionTimeout: deadline, Repository: repository, Queries: queries}
	return serveHTTP(ctx, service, store, eventsTransport, settings.apiToken, executionapp.NewQueries(repository, registry, service))
}

func serveHTTP(ctx context.Context, executions *executionapp.Service, store *artifact.Store, eventsConfig *rest.EventsConfig, token string, queries *executionapp.Queries) error {
	publicURL := os.Getenv("PUBLIC_URL")
	if publicURL == "" {
		publicURL = "http://localhost:8000"
	}
	server := &http.Server{
		Addr: ":8000",
		Handler: api.NewHandler(executions, api.Config{
			Executions: queries,
			Token:      token,
			Catalog:    catalogservice.New(executions.Catalog),
			PublicURL:  publicURL,
			Artifacts:  store,
			Events:     eventsConfig,
		}),
		ReadHeaderTimeout: 5 * time.Second,
	}
	listener, err := net.Listen("tcp", server.Addr)
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "starting API", "address", server.Addr)
	return serve(ctx, server, listener)
}

// serve owns the listener and shutdown goroutine, canceling request contexts on
// shutdown and waiting for active handlers before releasing their dependencies.
func serve(ctx context.Context, server *http.Server, listener net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	server.BaseContext = func(net.Listener) context.Context { return ctx }
	stopped := make(chan error, 1)
	go func() {
		<-ctx.Done()
		// Cleanup must outlive cancellation, but retains metadata and a deadline.
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), httpShutdownTimeout)
		defer cancel()
		err := server.Shutdown(shutdownCtx)
		if err != nil {
			err = errors.Join(err, server.Close())
		}
		stopped <- err
	}()

	err := server.Serve(listener)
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
