package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/internal/migrations"
)

func main() {
	logging.Configure(os.Stdout, "migrate")
	if err := run(); err != nil {
		slog.Error("history migration failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	steps := flag.Int("steps", 0, "Signed migration steps; zero applies all pending up migrations")
	flag.Parse()
	address := os.Getenv(history.EnvDatabaseURL)
	if address == "" {
		return fmt.Errorf("%s is required", history.EnvDatabaseURL)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := migrations.Run(ctx, address, *steps); err != nil {
		return err
	}
	slog.InfoContext(ctx, "history migrations are current")
	return nil
}
