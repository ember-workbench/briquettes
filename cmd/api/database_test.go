package main

import (
	"context"
	"testing"
	"time"

	"github.com/ember-workbench/briquettes/internal/database"
	"github.com/ember-workbench/briquettes/internal/history"
	"github.com/ember-workbench/briquettes/internal/migrations"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
)

const (
	serviceDatabaseTestStartupTimeout = 60 * time.Second
	serviceDatabaseTestCleanupTimeout = 15 * time.Second
	serviceDatabaseTestImage          = "postgres:17"
)

func TestConfiguredServiceDatabaseChecksSchemaWithoutHistory(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), serviceDatabaseTestStartupTimeout)
	defer cancel()
	container, err := tcpostgres.Run(ctx, serviceDatabaseTestImage, tcpostgres.WithDatabase("briquettes_api"), tcpostgres.WithUsername("briquettes_api"), tcpostgres.WithPassword("synthetic-service-test"), tcpostgres.BasicWaitStrategies())
	require.NoError(t, err)
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), serviceDatabaseTestCleanupTimeout)
		defer cancel()
		require.NoError(t, container.Terminate(cleanup))
	})
	address, err := container.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	t.Setenv(database.EnvURL, address)
	t.Setenv(history.EnvIngestToken, "")
	configuration, err := loadSettings()
	require.NoError(t, err)
	require.Empty(t, configuration.history.ingestToken)
	pool, err := openDatabase(ctx, configuration.databaseURL)
	require.ErrorContains(t, err, "service database schema missing; run migrate")
	require.Nil(t, pool)
	require.NoError(t, migrations.Run(ctx, address, 0))
	pool, err = openDatabase(ctx, configuration.databaseURL)
	require.NoError(t, err)
	defer pool.Close()
	var schema string
	require.NoError(t, pool.QueryRow(ctx, "SELECT current_schema()").Scan(&schema))
	require.Equal(t, "public", schema)
	backend, err := startHistory(ctx, pool, configuration.history, nil, nil, "")
	require.NoError(t, err)
	require.Nil(t, backend)
	// A history construction failure must leave the service-owned pool usable.
	_, err = startHistory(ctx, pool, historySettings{ingestToken: "token"}, nil, nil, "")
	require.ErrorContains(t, err, "namespace")
	require.NoError(t, pool.Ping(ctx))
	_, err = pool.Exec(ctx, "UPDATE schema_migrations SET dirty=true")
	require.NoError(t, err)
	rejected, err := openDatabase(ctx, address)
	require.ErrorContains(t, err, "dirty true")
	require.Nil(t, rejected)
}
