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

	"github.com/ember-workbench/briquettes/internal/api"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/history/postgres"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/temporalconfig"

	"go.temporal.io/sdk/client"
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
	settings := loadSettings()
	pool, err := openDatabase(ctx, settings.databaseURL)
	if err != nil {
		return err
	}
	if pool == nil {
		return fmt.Errorf("DATABASE_URL is required")
	}
	defer pool.Close()
	catalog, err := definition.LoadCatalog(setting(definition.EnvFactoryConfig, definition.DefaultFactoryConfig), setting(definition.EnvWorkflowTemplateDirectory, definition.DefaultWorkflowTemplateDir))
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}
	store, err := artifact.New(setting(artifact.EnvDirectory, artifact.DefaultDirectory))
	if err != nil {
		return err
	}
	deadline, err := time.ParseDuration(setting("RUN_EXECUTION_TIMEOUT", api.DefaultExecutionTimeout.String()))
	if err != nil || deadline <= 0 {
		return fmt.Errorf("RUN_EXECUTION_TIMEOUT must be a positive duration")
	}
	temporalOptions := temporalconfig.Options()
	temporalClient, err := client.DialContext(ctx, temporalOptions)
	if err != nil {
		return err
	}
	defer temporalClient.Close()
	var historyBackend *historyRuntime
	if pool != nil && settings.apiToken != "" {
		historyBackend, err = startHistory(ctx, pool, store, temporalClient.WorkflowService(), temporalOptions.Namespace)
		if err != nil {
			return err
		}
	}
	var historyTransport *api.HistoryConfig
	if historyBackend != nil {
		defer historyBackend.Close()
		historyTransport = historyBackend.transport
	}
	repository := postgres.New(pool)
	queries := history.NewQueries(repository)
	if historyTransport == nil {
		historyTransport = &api.HistoryConfig{Queries: queries}
	}
	return serveHTTP(ctx, &api.RunService{Client: temporalClient, Catalog: catalog, ExecutionTimeout: deadline, Repository: repository, Queries: queries}, store, historyTransport, settings.apiToken)
}

func serveHTTP(ctx context.Context, runs *api.RunService, store *artifact.Store, historyConfig *api.HistoryConfig, token string) error {
	publicURL := os.Getenv("PUBLIC_URL")
	if publicURL == "" {
		publicURL = "http://localhost:8000"
	}
	server := &http.Server{
		Addr: ":8000",
		Handler: api.NewHandler(runs, api.Config{
			Token:     token,
			Catalog:   runs.Catalog,
			PublicURL: publicURL,
			Artifacts: store,
			History:   historyConfig,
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
