package capture

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCaptureConfigurationRequiresAPIServiceSettings(t *testing.T) {
	t.Setenv("API_SERVICE_URL", "")
	t.Setenv("API_SERVICE_TOKEN", "")
	t.Setenv("API_TOKEN", "server-only-token")
	t.Setenv("HISTORY_OUTBOX_DIR", "")
	t.Setenv("HISTORY_OUTBOX_CAPACITY_BYTES", "")
	config, err := LoadConfig("/workspaces")
	require.NoError(t, err)
	require.False(t, config.Enabled())
	t.Setenv("API_SERVICE_URL", "http://api:8000")
	_, err = LoadConfig("/workspaces")
	require.Error(t, err)
	t.Setenv("API_SERVICE_TOKEN", "secret")
	config, err = LoadConfig("/workspaces")
	require.NoError(t, err)
	require.True(t, config.Enabled())
	require.Equal(t, int64(1073741824), config.Capacity)
	require.Equal(t, filepath.Join("/workspaces", "history-outbox"), config.Directory)
	t.Setenv("HISTORY_OUTBOX_CAPACITY_BYTES", "-1")
	_, err = LoadConfig("/workspaces")
	require.Error(t, err)
}
