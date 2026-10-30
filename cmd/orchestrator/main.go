// orchestrator runs only the orchestrator service. Compose starts this executable directly.
package main

import (
	"log/slog"
	"os"

	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/temporalconfig"
	"github.com/ember-workbench/briquettes/internal/workflows/orchestrator"
)

func main() {
	logging.Configure(os.Stdout, "orchestrator")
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
	temporalWorker := worker.New(temporalClient, orchestrator.TaskQueue, worker.Options{})
	host, err := newOrchestrator()
	if err != nil {
		return err
	}
	temporalWorker.RegisterWorkflowWithOptions(host.Workflow, workflow.RegisterOptions{Name: orchestrator.WorkflowName})
	slog.Info("starting orchestrator", "task_queue", orchestrator.TaskQueue)
	return temporalWorker.Run(worker.InterruptCh())
}
