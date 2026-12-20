//go:build integration

package postgres_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/tests/fixtures/postgrestest"
)

func TestMain(m *testing.M) { postgrestest.Run(m) }

// Starting replicas can enter the init container together on an empty database.
func TestConcurrentReplicaMigrations(t *testing.T) {
	address := postgrestest.Database(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	var results [3]error
	var replicas sync.WaitGroup
	start := make(chan struct{})
	for i := range results {
		replicas.Go(func() {
			<-start
			results[i] = postgres.Migrate(ctx, address)
		})
	}
	close(start)
	replicas.Wait()
	for _, err := range results {
		require.NoError(t, err)
	}
	pool, err := postgres.Connect(ctx, address)
	require.NoError(t, err)
	defer pool.Close()
	_, err = pool.Exec(ctx, "SELECT work_items.id, river_job.id FROM work_items CROSS JOIN river_job LIMIT 0")
	require.NoError(t, err)
}
