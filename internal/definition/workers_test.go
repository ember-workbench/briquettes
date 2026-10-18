package definition

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoadWorkersIndependentOfWorkflows(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "coder.yaml"), []byte("queue: coding\nrevision: '1'\nworkspace_owner: files\noperations: [git.checkout, agent.run]\n"), 0600))
	workers, err := LoadWorkers(root)
	require.NoError(t, err)
	require.Equal(t, "coding", workers["coder"].Queue)
	require.Equal(t, "files", workers["coder"].WorkspaceOwner)
	require.Equal(t, []string{"agent.run", "git.checkout"}, workers["coder"].Operations)
}

func TestLoadWorkersRejectsInvalidDescriptors(t *testing.T) {
	valid := "queue: coding\nrevision: '1'\nworkspace_owner: files\noperations: [git.checkout, agent.run]\n"
	for name, text := range map[string]string{
		"operation":     strings.ReplaceAll(valid, "agent.run", "unknown"),
		"queue":         strings.ReplaceAll(valid, "queue: coding", "queue: ''"),
		"revision":      strings.ReplaceAll(valid, "revision: '1'", "revision: ''"),
		"owner":         strings.ReplaceAll(valid, "workspace_owner: files", "workspace_owner: ../escape"),
		"no_owner":      strings.ReplaceAll(valid, "workspace_owner: files\n", ""),
		"no_operations": strings.ReplaceAll(valid, "[git.checkout, agent.run]", "[]"),
		"unknown_field": valid + "typo: true\n",
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(root, "coder.yaml"), []byte(text), 0600))
			_, err := LoadWorkers(root)
			require.Error(t, err)
		})
	}
	root := t.TempDir()
	_, err := LoadWorkers(root)
	require.Error(t, err)
	for _, name := range []string{"coder.yaml", "other.yaml"} {
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte(valid), 0600))
	}
	_, err = LoadWorkers(root)
	require.ErrorContains(t, err, "queue")
}
