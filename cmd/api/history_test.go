package main

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestServiceSettingsSeparateDatabaseFromHistory(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("HISTORY_INGEST_TOKEN", "")
	settings, err := loadSettings()
	require.NoError(t, err)
	require.Empty(t, settings.databaseURL)
	t.Setenv("DATABASE_URL", "postgres://example.invalid/service")
	settings, err = loadSettings()
	require.NoError(t, err)
	require.Equal(t, "postgres://example.invalid/service", settings.databaseURL)
	require.Empty(t, settings.history.ingestToken)
	t.Setenv("DATABASE_URL", "")
	t.Setenv("HISTORY_INGEST_TOKEN", "synthetic-ingestion")
	_, err = loadSettings()
	require.ErrorContains(t, err, "DATABASE_URL")
	t.Setenv("DATABASE_URL", "postgres://example.invalid/service")
	settings, err = loadSettings()
	require.NoError(t, err)
	require.Equal(t, "synthetic-ingestion", settings.history.ingestToken)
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
