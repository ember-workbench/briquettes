// api exposes HTTP/A2A ingress and translates job operations into Temporal calls.
// It does not register or execute workflows or activities.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"example.com/software-factory/internal/api"
	"example.com/software-factory/internal/artifact"
	"example.com/software-factory/internal/definition"

	"go.temporal.io/sdk/client"
)

func main() {
	if err := run(); err != nil {
		slog.Error("API stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	catalog, err := definition.Load(setting("WORKFLOW_DIR", "config/workflows"), setting("WORKER_DESCRIPTOR_DIR", "config/workers"), setting("PERSONA_DIR", "config/personas"))
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}
	defaultWorkflow := setting("DEFAULT_WORKFLOW", "software-change")
	if _, ok := catalog.Workflow(defaultWorkflow); !ok {
		return fmt.Errorf("default workflow %q is not configured", defaultWorkflow)
	}
	store, err := artifact.New(setting("ARTIFACT_DIR", "output/artifacts"))
	if err != nil {
		return err
	}
	deadline, err := time.ParseDuration(setting("JOB_EXECUTION_TIMEOUT", "24h"))
	if err != nil || deadline <= 0 {
		return fmt.Errorf("JOB_EXECUTION_TIMEOUT must be a positive duration")
	}
	address := os.Getenv("TEMPORAL_ADDRESS")
	if address == "" {
		address = "localhost:7233"
	}
	temporalClient, err := client.Dial(client.Options{HostPort: address})
	if err != nil {
		return err
	}
	defer temporalClient.Close()
	return serveHTTP(&api.TemporalJobs{Client: temporalClient, Catalog: catalog, DefaultWorkflow: defaultWorkflow, ExecutionTimeout: deadline}, store)
}

func serveHTTP(jobs *api.TemporalJobs, store *artifact.Store) error {
	publicURL := os.Getenv("PUBLIC_URL")
	if publicURL == "" {
		publicURL = "http://localhost:8000"
	}
	server := &http.Server{
		Addr: ":8000",
		Handler: api.NewHandler(jobs, api.Config{
			PublicURL: publicURL,
			DataDir:   "/data/jobs",
			Artifacts: store,
		}),
		ReadHeaderTimeout: 5 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			slog.Error("HTTP shutdown failed", "error", err)
		}
	}()

	slog.Info("starting API", "address", server.Addr)
	err := server.ListenAndServe()
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}

func setting(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
