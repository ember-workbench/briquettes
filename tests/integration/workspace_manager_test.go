package integration

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/ember-workbench/briquettes/internal/workflows/workspaceflow"
	"github.com/ember-workbench/briquettes/internal/workspacemanager"
	"github.com/ember-workbench/briquettes/pkg/rsync"
	"github.com/ember-workbench/briquettes/tests/fixtures/managedworkspace"
	"github.com/stretchr/testify/require"
)

func TestManagedWorkspaceSaveExcludesGeneratedCredentialsAndKeepsNativeHistory(t *testing.T) {
	fixture := newManagedProofFixture(t, managedworkspace.EndpointA)
	ctx, cancel := context.WithTimeout(context.Background(), managedProofTimeout)
	defer cancel()
	target, err := fixture.manager.target(ctx)
	require.NoError(t, err)
	target.Queue = managedworkspace.SharedQueue
	config := workspacemanager.Config{Root: t.TempDir(), Transfer: rsync.Client{KeyFile: managedworkspace.SSHClientKey, KnownHosts: managedworkspace.SSHKnownHosts}}
	manager, err := workspacemanager.New(config)
	require.NoError(t, err)
	seed := workspaceflow.CopyRef{ExecutionID: fixture.id, Group: "development", RunID: "seed", StepID: "prepare", Visit: 1}
	seedPath, err := manager.CopyPath(seed)
	require.NoError(t, err)
	require.NoError(t, os.CopyFS(seedPath, os.DirFS(fixture.manager.seed)))
	files := map[string]string{
		"workspaces/working/conversations/report/native-home/.claude/mcp.json":                      "generated-secret",
		"workspaces/working/conversations/report/native-home/.claude/projects/project/native.jsonl": "conversation history",
		"workspaces/working/workspace/.claude/mcp.json":                                             "checked-in project configuration",
	}
	for name, body := range files {
		path := filepath.Join(seedPath, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
		require.NoError(t, os.WriteFile(path, []byte(body), 0600))
	}
	input := fixture.input(1).Request.Setup
	input.Target, input.Source = target, &seed
	_, err = manager.Setup(ctx, input)
	require.NoError(t, err)
	saved, err := manager.Save(ctx, workspaceflow.SaveInput{Invocation: input.Invocation, Group: input.Group, RunID: "saved", Target: target})
	require.NoError(t, err)
	// Reconstruct the manager against the same store: successful copies need no
	// in-memory reservation or transfer journal to survive manager replacement.
	restarted, err := workspacemanager.New(config)
	require.NoError(t, err)
	copyPath, err := restarted.CopyPath(saved)
	require.NoError(t, err)
	for name, body := range files {
		data, err := os.ReadFile(filepath.Join(copyPath, name))
		if body == "generated-secret" {
			require.ErrorIs(t, err, os.ErrNotExist)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, body, string(data))
	}
	require.NoError(t, restarted.Cleanup(ctx, workspaceflow.CleanupInput{Target: target, Saved: saved}))
}
