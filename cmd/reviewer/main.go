// reviewer runs only the reviewer service. Compose starts this executable directly.
package main

import (
	"log/slog"
	"os"

	"example.com/software-factory/internal/contracts"
	"example.com/software-factory/internal/harness"
	"example.com/software-factory/internal/reviewer"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
)

func main() {
	if err := run(); err != nil {
		slog.Error("reviewer stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := harness.LoadConfig()
	if err != nil {
		return err
	}
	briquettes, err := harness.New(cfg)
	if err != nil {
		return err
	}
	activityHandler := &reviewer.Activity{Harness: briquettes, ProjectDir: "/opt/factory/demo", ReviewDir: "/reviews"}

	address := os.Getenv("TEMPORAL_ADDRESS")
	if address == "" {
		address = "localhost:7233"
	}
	temporalClient, err := client.Dial(client.Options{HostPort: address})
	if err != nil {
		return err
	}
	defer temporalClient.Close()
	// This process polls only its own queue. Run one CLI at a time per container;
	// additional containers can poll the same queue to process jobs in parallel.
	temporalWorker := worker.New(temporalClient, contracts.ReviewerQueue, worker.Options{MaxConcurrentActivityExecutionSize: 1})
	temporalWorker.RegisterActivityWithOptions(activityHandler.ReviewCandidate, activity.RegisterOptions{Name: contracts.ReviewerActivity})
	slog.Info("starting reviewer", "task_queue", contracts.ReviewerQueue)
	return temporalWorker.Run(worker.InterruptCh())
}
