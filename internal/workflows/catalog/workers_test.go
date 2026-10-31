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
	require.NoError(t, os.WriteFile(filepath.Join(root, "factory.yaml"), []byte(workerFactory("queue: coding\nrevision: '1'\nworkspace_group: files\noperations: [agent.implement, agent.review, agent.report, workspace.prepare, git.commit, git.push]\n")), 0600))
	workers, err := LoadFactoryWorkers(filepath.Join(root, "factory.yaml"), testRegistry(t))
	require.NoError(t, err)
	require.Equal(t, "coding", workers["coder"].Queue)
	require.Equal(t, "files", workers["coder"].WorkspaceGroup)
	require.Equal(t, []string{"agent.implement", "agent.report", "agent.review", "git.commit", "git.push", "workspace.prepare"}, workers["coder"].Operations)
}

func TestLoadFactoryWorkersRejectsInvalidCapabilities(t *testing.T) {
	valid := "queue: coding\nrevision: '1'\nworkspace_group: files\noperations: [agent.implement, agent.review, agent.report, workspace.prepare, git.commit, git.push]\n"
	for name, text := range map[string]string{
		"type":              strings.ReplaceAll(valid, "agent.implement", "unknown"),
		"queue":             strings.ReplaceAll(valid, "queue: coding", "queue: ''"),
		"revision":          strings.ReplaceAll(valid, "revision: '1'", "revision: ''"),
		"owner":             strings.ReplaceAll(valid, "workspace_group: files", "workspace_group: ../escape"),
		"no_owner":          strings.ReplaceAll(valid, "workspace_group: files\n", ""),
		"no_operations":     strings.ReplaceAll(valid, "[agent.implement, agent.review, agent.report, workspace.prepare, git.commit, git.push]", "[]"),
		"unknown_field":     valid + "typo: true\n",
		"removed_owner":     strings.ReplaceAll(valid, "workspace_group:", "workspace_owner:"),
		"removed_namespace": strings.ReplaceAll(valid, "workspace_group:", "namespace:"),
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
