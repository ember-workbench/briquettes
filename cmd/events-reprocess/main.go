package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	apidatabase "github.com/ember-workbench/briquettes/internal/api/database"
	"github.com/ember-workbench/briquettes/internal/api/database/migrations"
	eventrepo "github.com/ember-workbench/briquettes/internal/api/repositories/events"
	"github.com/ember-workbench/briquettes/internal/logging"
)

const reprocessingTimeout = 30 * time.Second

func main() {
	logging.Configure(os.Stdout, "events-reprocess")
	if err := run(); err != nil {
		slog.Error("event reprocessing failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	id := flag.String("record", "", "Reprocess one immutable source record")
	all := flag.Bool("all", false, "Reprocess every source record through the API processor")
	flag.Parse()
	if (*id == "" && !*all) || (*id != "" && *all) {
		return fmt.Errorf("supply exactly one of --record or --all")
	}
	address := os.Getenv(apidatabase.EnvURL)
	if address == "" {
		return fmt.Errorf("%s is required", apidatabase.EnvURL)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, reprocessingTimeout)
	defer cancel()
	pool, err := pgxpool.New(ctx, address)
	if err != nil {
		return err
	}
	defer pool.Close()
	repository := eventrepo.New(pool)
	if err := migrations.CheckSchema(ctx, pool); err != nil {
		return err
	}
	if err := repository.Reprocess(ctx, *id); err != nil {
		return err
	}
	slog.InfoContext(ctx, "source records queued for reprocessing", "record_id", *id, "all", *all)
	return nil
}
