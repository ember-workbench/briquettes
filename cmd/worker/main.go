// worker polls one configured activity queue. Personas are configuration, not
// service-role switches; this executable never serves API or workflow tasks.
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"

	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"

	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/temporalconfig"
	workerhost "github.com/ember-workbench/briquettes/internal/worker"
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
	if err := initializeRuntime(context.Background(), &c); err != nil {
		return err
	}
	connection, err := client.Dial(temporalconfig.Options())
	if err != nil {
		return err
	}
	defer connection.Close()
	captureRuntime, err := startCapture(context.Background(), &c)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, captureRuntime.Close()) }()

	registrations, err := activityRegistrations(c)
	if err != nil {
		return err
	}
	host, err := workerhost.New(connection, c.Descriptor, registrations...)
	if err != nil {
		return err
	}
	if err := host.SetActivityInitializer(captureRuntime.Refresh); err != nil {
		return err
	}
	slog.Info("starting configured worker", logging.WorkerID, c.Descriptor.ID, logging.WorkerRevision, c.Descriptor.Revision, "queue", c.Descriptor.Queue)
	if err := host.Start(); err != nil {
		return err
	}
	defer host.Stop()
	<-worker.InterruptCh()
	return nil
}
