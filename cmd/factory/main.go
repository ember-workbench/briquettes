// factory starts one service role. Compose runs this binary in separate
// containers, each polling its own Temporal task queue or serving ingress.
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

	"example.com/software-factory/internal/agent"
	"example.com/software-factory/internal/config"
	"example.com/software-factory/internal/harness"
	"example.com/software-factory/internal/orchestration"
	"example.com/software-factory/internal/transport"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
)

func main() {
	if err := run(); err != nil {
		slog.Error("factory stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	switch cfg.Role {
	case "api", "orchestrator", "coder", "reviewer":
	default:
		return fmt.Errorf("unknown WORKER_ROLE %q", cfg.Role)
	}

	temporalClient, err := connectTemporal(cfg.TemporalAddress)
	if err != nil {
		return err
	}
	defer temporalClient.Close()

	if cfg.Role == "api" {
		return serveHTTP(cfg, &orchestration.Jobs{Client: temporalClient})
	}
	return runWorker(cfg, temporalClient)
}

func runWorker(cfg config.Config, temporalClient client.Client) error {
	if cfg.Role == "orchestrator" {
		temporalWorker := worker.New(temporalClient, orchestration.OrchestratorQueue, worker.Options{})
		temporalWorker.RegisterWorkflow(orchestration.Workflow)
		return temporalWorker.Run(worker.InterruptCh())
	}

	briquettes, err := harness.New(cfg.Harness)
	if err != nil {
		return err
	}
	activities := &agent.Activities{
		Harness:    briquettes,
		ProjectDir: cfg.ProjectDir,
		DataDir:    cfg.DataDir,
		ReviewDir:  cfg.ReviewDir,
	}
	queue := orchestration.CoderQueue
	activityName := orchestration.CoderActivity
	var activityFunc any = activities.Code
	if cfg.Role == "reviewer" {
		queue = orchestration.ReviewerQueue
		activityName = orchestration.ReviewerActivity
		activityFunc = activities.ReviewCandidate
	}

	// Each container executes one harness at a time. Temporal still owns task
	// delivery and retries; additional containers can poll the same task queue.
	temporalWorker := worker.New(temporalClient, queue, worker.Options{
		MaxConcurrentActivityExecutionSize: 1,
	})
	temporalWorker.RegisterActivityWithOptions(activityFunc, activity.RegisterOptions{Name: activityName})
	slog.Info("starting worker", "role", cfg.Role, "task_queue", queue)
	return temporalWorker.Run(worker.InterruptCh())
}

func serveHTTP(cfg config.Config, jobs *orchestration.Jobs) error {
	server := &http.Server{
		Addr: cfg.ListenAddress,
		Handler: transport.NewHandler(jobs, transport.Config{
			PublicURL: cfg.PublicURL,
			DataDir:   cfg.DataDir,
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

func connectTemporal(address string) (client.Client, error) {
	var lastErr error
	for attempt := 0; attempt < 30; attempt++ {
		temporalClient, err := client.Dial(client.Options{HostPort: address})
		if err == nil {
			return temporalClient, nil
		}
		lastErr = err
		slog.Info("waiting for Temporal", "address", address, "error", err)
		time.Sleep(2 * time.Second)
	}
	return nil, fmt.Errorf("connect to Temporal: %w", lastErr)
}
