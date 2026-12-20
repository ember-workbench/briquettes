//go:build integration

// Package postgrestest provisions isolated databases for tagged persistence tests.
package postgrestest

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/ember-workbench/briquettes/internal/postgres"
)

// Start the shared container only for tests that request a database.
const (
	databaseImage    = "postgres:17"
	lifecycleTimeout = time.Minute
	adminURLEnv      = "BRIQUETTES_TEST_POSTGRES_URL"
)

var postgresContainer *tcpostgres.PostgresContainer
var startPostgres = sync.OnceValues(func() (string, error) {
	if address := os.Getenv(adminURLEnv); address != "" {
		return address, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), lifecycleTimeout)
	defer cancel()
	pg, err := tcpostgres.Run(ctx, databaseImage, tcpostgres.BasicWaitStrategies())
	postgresContainer = pg
	if err != nil {
		return "", err
	}
	return pg.ConnectionString(ctx, "sslmode=disable")
})

// Run executes a package suite and releases its lazily started PostgreSQL container.
func Run(m *testing.M) {
	code := m.Run()
	if postgresContainer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), lifecycleTimeout)
		if err := postgresContainer.Terminate(ctx); err != nil {
			fmt.Fprintln(os.Stderr, err)
			code = 1
		}
		cancel()
	}
	os.Exit(code)
}

// Database creates an empty isolated database and drops it at test cleanup.
func Database(t *testing.T) string {
	t.Helper()
	ctx := t.Context()
	postgresURL, err := startPostgres()
	require.NoError(t, err)
	admin, err := pgx.Connect(ctx, postgresURL)
	require.NoError(t, err)
	name := "test_" + uuid.NewString()
	quoted := pgx.Identifier{name}.Sanitize()
	_, err = admin.Exec(ctx, "CREATE DATABASE "+quoted)
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), lifecycleTimeout)
		defer cancel()
		_, err := admin.Exec(ctx, "DROP DATABASE "+quoted)
		require.NoError(t, admin.Close(ctx))
		require.NoError(t, err)
	})
	uri, err := url.Parse(postgresURL)
	require.NoError(t, err)
	uri.Path = "/" + name
	return uri.String()
}

// Pool opens a migrated, test-owned database and registers cleanup.
func Pool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	address := Database(t)
	require.NoError(t, postgres.Migrate(t.Context(), address))
	pool, err := postgres.Connect(t.Context(), address)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return pool
}
