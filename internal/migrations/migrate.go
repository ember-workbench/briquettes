// Package migrations owns explicit schema changes and their resource lifecycle.
package migrations

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/ember-workbench/briquettes/db"
)

const (
	lockTimeout                 = 10 * time.Second
	statementTimeout            = 30 * time.Second
	connectionTimeout           = 10 * time.Second
	statementTimeoutParameter   = "x-statement-timeout"
	connectionTimeoutParameter  = "connect_timeout"
	sessionLockTimeoutParameter = "lock_timeout"
	migrationSourceDriver       = "iofs"
	migrationSourceDirectory    = "migrations"
)

// Run applies every pending migration when steps is zero, or explicitly moves
// by the supplied signed number of versions. Cancellation waits for the current
// SQL migration to complete before its connection/source are closed.
func Run(ctx context.Context, databaseURL string, steps int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	address, err := url.Parse(databaseURL)
	if err != nil {
		return fmt.Errorf("invalid service migration database URL")
	}
	query := address.Query()
	query.Set(statementTimeoutParameter, strconv.FormatInt(statementTimeout.Milliseconds(), 10))
	query.Set(connectionTimeoutParameter, strconv.Itoa(int(connectionTimeout/time.Second)))
	query.Set(sessionLockTimeoutParameter, strconv.FormatInt(lockTimeout.Milliseconds(), 10))
	address.RawQuery = query.Encode()
	source, err := iofs.New(db.Migrations, migrationSourceDirectory)
	if err != nil {
		return fmt.Errorf("open embedded migrations: %w", err)
	}
	migrator, err := migrate.NewWithSourceInstance(migrationSourceDriver, source, address.String())
	if err != nil {
		return errors.Join(fmt.Errorf("open migration database: %w", err), source.Close())
	}
	migrator.LockTimeout = lockTimeout
	result := make(chan error, 1)
	go func() {
		if steps == 0 {
			result <- migrator.Up()
		} else {
			result <- migrator.Steps(steps)
		}
	}()
	var runErr error
	select {
	case runErr = <-result:
	case <-ctx.Done():
		select {
		case migrator.GracefulStop <- true:
			runErr = <-result
		case runErr = <-result:
		}
		runErr = errors.Join(ctx.Err(), runErr)
	}
	if errors.Is(runErr, migrate.ErrNoChange) && ctx.Err() == nil {
		runErr = nil
	}
	sourceErr, databaseErr := migrator.Close()
	if err := errors.Join(runErr, sourceErr, databaseErr); err != nil {
		return fmt.Errorf("apply service migrations: %w", err)
	}
	return nil
}
