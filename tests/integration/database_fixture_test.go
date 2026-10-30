package integration

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

const (
	integrationSchemaEntropyBytes = 12
	integrationSchemaPrefix       = "integration_"
)

func testDatabase(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()
	address := postgresAddress(t)
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, address)
	require.NoError(t, err)
	var nonce [integrationSchemaEntropyBytes]byte
	_, err = rand.Read(nonce[:])
	require.NoError(t, err)
	schema := integrationSchemaPrefix + hex.EncodeToString(nonce[:])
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
