package main

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	apiauth "github.com/ember-workbench/briquettes/internal/api/auth"
	apidatabase "github.com/ember-workbench/briquettes/internal/api/database"
	"github.com/ember-workbench/briquettes/internal/api/database/migrations"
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
	t.Setenv(apidatabase.EnvURL, address)
	t.Setenv(apiauth.EnvToken, "")
	configuration := loadSettings()
	require.Empty(t, configuration.apiToken)
	pool, err := apidatabase.Open(ctx, configuration.databaseURL)
	require.ErrorContains(t, err, "service database schema missing; run migrate")
	require.Nil(t, pool)
	require.NoError(t, migrations.Run(ctx, address, 0))
	pool, err = apidatabase.Open(ctx, configuration.databaseURL)
	require.NoError(t, err)
	defer pool.Close()
	var schema string
	require.NoError(t, pool.QueryRow(ctx, "SELECT current_schema()").Scan(&schema))
	require.Equal(t, "public", schema)
	require.Empty(t, configuration.apiToken) // API composition leaves history disabled.
	require.NoError(t, pool.Ping(ctx))
	// A history construction failure must leave the service-owned pool usable.
	_, err = startEvents(ctx, pool, nil, nil, "", nil)
	require.ErrorContains(t, err, "namespace")
	require.NoError(t, pool.Ping(ctx))
	_, err = pool.Exec(ctx, "UPDATE schema_migrations SET dirty=true")
	require.NoError(t, err)
	rejected, err := apidatabase.Open(ctx, address)
	require.ErrorContains(t, err, "dirty true")
	require.Nil(t, rejected)
}
