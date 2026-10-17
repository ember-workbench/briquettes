// orchestrator runs only the orchestrator service. Compose starts this executable directly.
package main

import (
	"log/slog"
	"os"

	"example.com/software-factory/internal/contracts"
	"example.com/software-factory/internal/orchestrator"
	"example.com/software-factory/internal/temporalconfig"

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
	temporalClient, err := client.Dial(temporalconfig.Options())
	if err != nil {
		return err
	}
	defer temporalClient.Close()
	// This process polls only its own queue. Temporal delivers the work.
	temporalWorker := worker.New(temporalClient, contracts.OrchestratorQueue, worker.Options{})
	temporalWorker.RegisterWorkflowWithOptions(orchestrator.Workflow, workflow.RegisterOptions{Name: contracts.WorkflowName})
	slog.Info("starting orchestrator", "task_queue", contracts.OrchestratorQueue)
	return temporalWorker.Run(worker.InterruptCh())
}
