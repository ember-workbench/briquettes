package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ember-workbench/briquettes/internal/database"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/migrations"
)

const databaseStartupTimeout = 10 * time.Second

type settings struct {
	databaseURL string
	history     historySettings
}

func loadSettings() (settings, error) {
	address := os.Getenv(database.EnvURL)
	result := settings{databaseURL: address, history: historySettings{ingestToken: os.Getenv(history.EnvIngestToken)}}
	if address == "" && result.history.ingestToken != "" {
		return result, fmt.Errorf("%s is required when history ingestion is configured", database.EnvURL)
	}
	return result, nil
}

// openDatabase belongs to the API composition root. Its caller owns closure,
// after every feature using the pool has stopped. Configured databases always
// undergo compatibility validation, including when history is disabled.
func openDatabase(ctx context.Context, address string) (*pgxpool.Pool, error) {
	if address == "" {
		return nil, nil
	}
	startup, cancel := context.WithTimeout(ctx, databaseStartupTimeout)
	defer cancel()
	pool, err := pgxpool.New(startup, address)
	if err != nil {
		return nil, fmt.Errorf("configure service database: %w", err)
	}
	if err := migrations.CheckSchema(startup, pool); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}
