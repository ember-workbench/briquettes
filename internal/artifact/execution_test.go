package artifact

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/stretchr/testify/require"
)

func TestExecutionStoreMovesWithWorkspaceGroup(t *testing.T) {
	root := t.TempDir()
	store, err := NewExecutionStore(root, "development")
	require.NoError(t, err)
	inv := steps.Invocation{ExecutionID: "job", StepID: "implement", Visit: 1}
	require.NoError(t, store.SaveReceipt(context.Background(), inv, "input", "accepted"))
	path := filepath.Join(root, "executions", "job", "development", "receipts", "implement", "1.json")
	_, err = os.Stat(path)
	require.NoError(t, err)
	other, err := NewExecutionStore(root, "other")
	require.NoError(t, err)
	var result string
	found, err := other.LoadReceipt(context.Background(), inv, "input", &result)
	require.NoError(t, err)
	require.False(t, found)
	for _, group := range []string{"", "../other", "a/b"} {
		_, err := NewExecutionStore(root, group)
		require.Error(t, err)
	}
}
