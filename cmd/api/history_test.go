package main

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestHistoryConfigurationRequiresDatabaseAndCredentialTogether(t *testing.T) {
	t.Setenv("HISTORY_DATABASE_URL", "")
	t.Setenv("HISTORY_INGEST_TOKEN", "")
	settings, err := loadHistorySettings()
	require.NoError(t, err)
	require.Empty(t, settings.databaseURL)
	t.Setenv("HISTORY_DATABASE_URL", "postgres://example.invalid/history")
	_, err = loadHistorySettings()
	require.ErrorContains(t, err, "HISTORY_INGEST_TOKEN")
	t.Setenv("HISTORY_DATABASE_URL", "")
	t.Setenv("HISTORY_INGEST_TOKEN", "synthetic-ingestion")
	_, err = loadHistorySettings()
	require.ErrorContains(t, err, "HISTORY_DATABASE_URL")
	t.Setenv("HISTORY_DATABASE_URL", "postgres://example.invalid/history")
	settings, err = loadHistorySettings()
	require.NoError(t, err)
	require.Equal(t, "synthetic-ingestion", settings.ingestToken)
}
