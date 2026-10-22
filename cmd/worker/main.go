// worker polls one configured activity queue. Personas are configuration, not
// service-role switches; this executable never serves API or workflow tasks.
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"

	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/temporalconfig"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
)

func main() {
	logging.Configure(os.Stdout, "worker")
	if err := run(); err != nil {
		slog.Error("worker stopped", "error", err)
		os.Exit(1)
	}
}
func run() (resultErr error) {
	c, err := loadConfig()
	if err != nil {
		return err
	}
	connection, err := client.Dial(temporalconfig.Options())
	if err != nil {
		return err
	}
	defer connection.Close()
	history, err := startHistory(context.Background(), &c)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, history.Close()) }()
	// This queue serves one durable worker identity. Serial activities preserve
	// private-workspace continuity; additional replicas need explicit storage fencing.
	c.activities = newActivityLifecycle()
	executor := worker.New(connection, c.Descriptor.Queue, worker.Options{MaxConcurrentActivityExecutionSize: 1})
	if err := registerActivities(executor, c); err != nil {
		return err
	}
	slog.Info("starting configured worker", logging.WorkerID, c.Descriptor.ID, logging.WorkerRevision, c.Descriptor.Revision, "queue", c.Descriptor.Queue)
	return runWorker(executor, c.activities, worker.InterruptCh())
}
