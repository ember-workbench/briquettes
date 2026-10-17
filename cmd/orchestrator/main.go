// orchestrator runs only the orchestrator service. Compose starts this executable directly.
package main

import (
	"log/slog"
	"os"

	"example.com/software-factory/internal/contracts"
	"example.com/software-factory/internal/orchestrator"

	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
)

func main() {
	if err := run(); err != nil {
		slog.Error("orchestrator stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	address := os.Getenv("TEMPORAL_ADDRESS")
	if address == "" {
		address = "localhost:7233"
	}
	temporalClient, err := client.Dial(client.Options{HostPort: address})
	if err != nil {
		return err
	}
	defer temporalClient.Close()
	// This process polls only its own queue. Temporal delivers the work.
	temporalWorker := worker.New(temporalClient, contracts.OrchestratorQueue, worker.Options{})
	temporalWorker.RegisterWorkflowWithOptions(orchestrator.Workflow, workflow.RegisterOptions{Name: contracts.WorkflowName})
	temporalWorker.RegisterWorkflowWithOptions(orchestrator.ConfiguredWorkflow, workflow.RegisterOptions{Name: contracts.ConfiguredWorkflowName})
	slog.Info("starting orchestrator", "task_queue", contracts.OrchestratorQueue)
	return temporalWorker.Run(worker.InterruptCh())
}
