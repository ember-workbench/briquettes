//go:build integration

package postgres_test

import (
	"testing"
	"time"

	"github.com/alexedwards/scs/pgxstore"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/auth/github"
	authdb "github.com/ember-workbench/briquettes/internal/auth/github/postgres"
	"github.com/ember-workbench/briquettes/tests/fixtures/postgrestest"
)

func TestMain(m *testing.M) { postgrestest.Run(m) }

func TestBrowserSessionRenewalCannotRestoreRevokedSession(t *testing.T) {
	ctx := t.Context()
	pool := postgrestest.Pool(t)
	store := pgxstore.NewWithCleanupInterval(pool, 0)
	first := authdb.NewRenewalStore(pool, store)
	second := authdb.NewRenewalStore(pool, store)
	now := time.Now()
	require.NoError(t, store.CommitCtx(ctx, "session", []byte("initial"), now.Add(time.Minute)))
	require.NoError(t, first.CommitCtx(ctx, "session", []byte("latest"), now.Add(3*time.Minute)))
	// An older concurrent renewal completing late cannot shorten the deadline or
	// overwrite the data associated with the later renewal.
	require.NoError(t, second.CommitCtx(ctx, "session", []byte("older"), now.Add(2*time.Minute)))
	data, found, err := store.FindCtx(ctx, "session")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, []byte("latest"), data)
	require.NoError(t, store.DeleteCtx(ctx, "session"))
	require.ErrorIs(t, first.CommitCtx(ctx, "session", []byte("late renewal"), now.Add(4*time.Minute)), github.ErrUnauthorized)
	_, found, err = store.FindCtx(ctx, "session")
	require.NoError(t, err)
	require.False(t, found)

	require.NoError(t, store.CommitCtx(ctx, "expired", []byte("expired"), now.Add(-time.Minute)))
	require.ErrorIs(t, second.CommitCtx(ctx, "expired", []byte("renewal"), now.Add(time.Minute)), github.ErrUnauthorized)
}
