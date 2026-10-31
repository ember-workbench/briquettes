package workspace

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWorkspaceNameControlsDirectory(t *testing.T) {
	m, err := New(t.TempDir(), "development")
	require.NoError(t, err)
	var id ID
	require.NoError(t, json.Unmarshal([]byte(`{"execution_id":"flow","group":"development","name":"working"}`), &id))
	first, err := m.Acquire(context.Background(), id)
	require.NoError(t, err)
	path := first.Path()
	require.NoError(t, os.WriteFile(filepath.Join(path, "edits"), []byte("retained"), 0600))
	require.NoError(t, first.Close())
	second, err := m.Acquire(context.Background(), id)
	require.NoError(t, err)
	require.Equal(t, path, second.Path())
	body, err := os.ReadFile(filepath.Join(second.Path(), "edits"))
	require.NoError(t, err)
	require.Equal(t, "retained", string(body))
	require.NoError(t, second.Close())
	for _, raw := range []string{
		`{"execution_id":"flow","group":"development","name":"clean"}`,
		`{"execution_id":"another-flow","group":"development","name":"working"}`,
	} {
		var other ID
		require.NoError(t, json.Unmarshal([]byte(raw), &other))
		lease, err := m.Acquire(context.Background(), other)
		require.NoError(t, err)
		require.NotEqual(t, path, lease.Path())
		_, err = os.Stat(filepath.Join(lease.Path(), "edits"))
		require.True(t, os.IsNotExist(err))
		require.NoError(t, lease.Close())
	}
}
