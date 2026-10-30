package database

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/api/database/migrations"
)

func testDatabase(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()
	address := postgresAddress(t)
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, address)
	require.NoError(t, err)
	var nonce [12]byte
	_, err = rand.Read(nonce[:])
	require.NoError(t, err)
	schema := "test_" + hex.EncodeToString(nonce[:])
	_, err = admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize())
	require.NoError(t, err)
	u, err := url.Parse(address)
	require.NoError(t, err)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	pool, err := pgxpool.New(ctx, u.String())
	require.NoError(t, err)
	t.Cleanup(func() {
		pool.Close()
		cleanupCtx, cancel := context.WithTimeout(context.Background(), testSchemaCleanupTimeout)
		defer cancel()
		_, err := admin.Exec(cleanupCtx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		if err != nil {
			t.Error(err)
		}
		admin.Close()
	})
	return pool, u.String()
}

func TestExecutionMigrationsResetDataAndKeepCursor(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 4))
	_, err := pool.Exec(ctx, "INSERT INTO jobs(id,recorded_cursor) VALUES('old-run',19)")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, "UPDATE history_publication SET value=19 WHERE singleton")
	require.NoError(t, err)
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	require.NoError(t, migrations.CheckSchema(ctx, pool))
	var count, cursor int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM executions").Scan(&count))
	require.Zero(t, count)
	require.NoError(t, pool.QueryRow(ctx, "SELECT value FROM event_publication WHERE singleton").Scan(&cursor))
	require.Equal(t, 19, cursor)
	require.NoError(t, migrations.Run(ctx, dsn, -3))
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM jobs").Scan(&count))
	require.Zero(t, count)
}

func TestDirtySchemaIsRejected(t *testing.T) {
	pool, dsn := testDatabase(t)
	ctx := context.Background()
	require.NoError(t, migrations.Run(ctx, dsn, 0))
	_, err := pool.Exec(ctx, "UPDATE schema_migrations SET dirty=true")
	require.NoError(t, err)
	require.ErrorContains(t, migrations.CheckSchema(ctx, pool), "dirty true")
	require.Error(t, migrations.Run(ctx, dsn, 0))
}
