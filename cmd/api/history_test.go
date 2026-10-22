package main

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestServiceCredentialAndDatabaseAreIndependent(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("API_TOKEN", "")
	t.Setenv("API_SERVICE_TOKEN", "sender-only-token")
	settings := loadSettings()
	require.Empty(t, settings.databaseURL)
	require.Empty(t, settings.apiToken)
	t.Setenv("API_TOKEN", "service-secret")
	settings = loadSettings()
	require.Equal(t, "service-secret", settings.apiToken)
	require.Empty(t, settings.databaseURL)
	t.Setenv("DATABASE_URL", "postgres://example.invalid/service")
	t.Setenv("API_TOKEN", "")
	settings = loadSettings()
	require.Equal(t, "postgres://example.invalid/service", settings.databaseURL)
	require.Empty(t, settings.apiToken)
}
func TestHistoryShutdownOnlyOwnsHistoryComponents(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	close(done)
	runtime := &historyRuntime{cancel: cancel, done: done}
	runtime.Close()
	require.ErrorIs(t, ctx.Err(), context.Canceled)
}
func TestServiceDatabaseStartupIsOptionalAndIndependent(t *testing.T) {
	pool, err := openDatabase(context.Background(), "")
	require.NoError(t, err)
	require.Nil(t, pool)
	_, err = openDatabase(context.Background(), "postgres://user:secret@%zz/service")
	require.ErrorContains(t, err, "configure service database")
	require.NotContains(t, err.Error(), "secret")
}
