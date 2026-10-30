package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoadFactoryWorkersIndependentOfTemplates(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "factory.yaml"), []byte(workerFactory("queue: coding\nrevision: '1'\nworkspace_owner: files\noperations: [agent.run]\n")), 0600))
	workers, err := LoadFactoryWorkers(filepath.Join(root, "factory.yaml"), testRegistry(t))
	require.NoError(t, err)
	require.Equal(t, "coding", workers["coder"].Queue)
	require.Equal(t, "files", workers["coder"].WorkspaceOwner)
	require.Equal(t, []string{"agent.run"}, workers["coder"].Operations)
}

func TestLoadFactoryWorkersRejectsInvalidCapabilities(t *testing.T) {
	valid := "queue: coding\nrevision: '1'\nworkspace_owner: files\noperations: [agent.run]\n"
	for name, text := range map[string]string{
		"operation":     strings.ReplaceAll(valid, "agent.run", "unknown"),
		"queue":         strings.ReplaceAll(valid, "queue: coding", "queue: ''"),
		"revision":      strings.ReplaceAll(valid, "revision: '1'", "revision: ''"),
		"owner":         strings.ReplaceAll(valid, "workspace_owner: files", "workspace_owner: ../escape"),
		"no_owner":      strings.ReplaceAll(valid, "workspace_owner: files\n", ""),
		"no_operations": strings.ReplaceAll(valid, "[agent.run]", "[]"),
		"unknown_field": valid + "typo: true\n",
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(root, "factory.yaml"), []byte(workerFactory(text)), 0600))
			_, err := LoadFactoryWorkers(filepath.Join(root, "factory.yaml"), testRegistry(t))
			require.Error(t, err)
		})
	}
	root := t.TempDir()
	_, err := LoadFactoryWorkers(filepath.Join(root, "factory.yaml"), testRegistry(t))
	require.Error(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(root, "factory.yaml"), []byte(workerFactory(valid)+"  other:\n    "+strings.ReplaceAll(strings.TrimSpace(valid), "\n", "\n    ")+"\n"), 0600))
	_, err = LoadFactoryWorkers(filepath.Join(root, "factory.yaml"), testRegistry(t))
	require.ErrorContains(t, err, "queue")
}

func workerFactory(descriptor string) string {
	return "schema_version: 1\nworkers:\n  coder:\n    " + strings.ReplaceAll(strings.TrimSpace(descriptor), "\n", "\n    ") + "\n"
}
