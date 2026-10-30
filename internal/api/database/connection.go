package database

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ember-workbench/briquettes/internal/api/database/migrations"
)

const databaseStartupTimeout = 10 * time.Second

// Open configures and checks the pool without applying migrations. Its caller owns closure,
// after every feature using the pool has stopped. Configured databases always
// undergo compatibility validation, including when event collection is disabled.
func Open(ctx context.Context, address string) (*pgxpool.Pool, error) {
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
