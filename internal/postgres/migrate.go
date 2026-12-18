// Package postgres opens PostgreSQL connections and installs Briquettes and River schemas.
package postgres

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"net/url"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"
)

//go:embed migrations/*.sql
var files embed.FS

const migrationLock = "briquettes/schema"

// Migrate serializes Briquettes and River migrations across starting replicas.
// Closing the dedicated connection releases the lock even after an error.
func Migrate(ctx context.Context, address string) (err error) {
	pool, err := Connect(ctx, address)
	if err != nil {
		return err
	}
	defer pool.Close()
	lock, err := pgx.ConnectConfig(ctx, pool.Config().ConnConfig)
	if err != nil {
		return fmt.Errorf("connect for schema lock: %w", err)
	}
	defer func() { err = errors.Join(err, lock.Close(context.WithoutCancel(ctx))) }()
	if _, err = lock.Exec(ctx, "SELECT pg_advisory_lock(hashtextextended(@key,0))", pgx.StrictNamedArgs{"key": migrationLock}); err != nil {
		return fmt.Errorf("lock schema migrations: %w", err)
	}

	source, err := iofs.New(files, "migrations")
	if err != nil {
		return err
	}
	m, err := migrate.NewWithSourceInstance("iofs", source, address)
	if err != nil {
		return errors.Join(fmt.Errorf("open migrations: %w", err), source.Close())
	}
	defer func() { a, b := m.Close(); err = errors.Join(err, a, b) }()
	if err = m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("migrate work items: %w", err)
	}
	migrator, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return err
	}
	_, err = migrator.Migrate(ctx, rivermigrate.DirectionUp, nil)
	return err
}

// Check the URI before passing it to either driver. Parse errors may include
// the complete credential, which must never reach the startup log.
func validateURI(address string) error {
	parsed, err := url.Parse(address)
	if err != nil || (parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") || parsed.Hostname() == "" || len(parsed.Path) < 2 {
		return errors.New("expected a PostgreSQL URI with a host and database name")
	}
	return nil
}
