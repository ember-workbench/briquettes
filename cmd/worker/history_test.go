package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/ember-workbench/briquettes/internal/capture"
	"github.com/ember-workbench/briquettes/internal/harness"
	"github.com/stretchr/testify/require"
)

func TestCaptureModelPreservesUnknownDefaultsAndSanitizesProvider(t *testing.T) {
	model := captureModel(harness.Config{Backend: "codex", BaseURL: "https://user:secret@gateway.example/v1?token=secret#private"})
	require.Equal(t, "default", model.SelectionPolicy)
	require.Empty(t, model.RequestedModel)
	require.Empty(t, model.ReportedModel)
	require.Equal(t, "https://gateway.example", model.Provider)
	model = captureModel(harness.Config{Backend: "codex", Model: "explicit-alias", CLIVersion: "0.162.1"})
	require.Equal(t, "explicit", model.SelectionPolicy)
	require.Equal(t, "explicit-alias", model.RequestedModel)
	require.Equal(t, "0.162.1", model.CLIVersion)
}

func TestWorkerHistoryLifecycleReleasesOutboxAfterStoppingSender(t *testing.T) {
	root := t.TempDir()
	t.Setenv("WORKER_ID", "investigator")
	t.Setenv("WORKER_DIR", root)
	t.Setenv("WORKSPACE_ROOT", filepath.Join(root, "workspaces"))
	t.Setenv("ARTIFACT_DIR", filepath.Join(root, "artifacts"))
	t.Setenv("AGENT_BACKEND", "mock")
	t.Setenv("HISTORY_INGEST_URL", "http://127.0.0.1:1")
	t.Setenv("HISTORY_INGEST_TOKEN", "secret")
	require.NoError(t, os.WriteFile(filepath.Join(root, "investigator.yaml"), []byte("queue: investigate\nrevision: '1'\nworkspace_owner: investigation-files\noperations: [agent.run]\n"), 0600))
	config, err := loadConfig()
	require.NoError(t, err)
	runtime, err := startHistory(context.Background(), &config)
	require.NoError(t, err)
	require.NotNil(t, config.Agent.Capture)
	directory := config.History.Directory
	require.NoError(t, runtime.Close())
	box, err := capture.OpenOutbox(directory, 1048576)
	require.NoError(t, err)
	require.NoError(t, box.Close())
}
