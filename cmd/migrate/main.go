package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	apidatabase "github.com/ember-workbench/briquettes/internal/api/database"
	"github.com/ember-workbench/briquettes/internal/api/database/migrations"
	"github.com/ember-workbench/briquettes/internal/logging"
)

func main() {
	logging.Configure(os.Stdout, "migrate")
	if err := run(); err != nil {
		slog.Error("service migration failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	steps := flag.Int("steps", 0, "Signed migration steps; zero applies all pending up migrations")
	flag.Parse()
	address := os.Getenv(apidatabase.EnvURL)
	if address == "" {
		return fmt.Errorf("%s is required", apidatabase.EnvURL)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := migrations.Run(ctx, address, *steps); err != nil {
		return err
	}
	slog.InfoContext(ctx, "service database migrations are current")
	return nil
}
