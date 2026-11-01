package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/capture"
	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/workflows/definition"

	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/githubci"
)

func TestCIActivityHasSingleRegistration(t *testing.T) {
	registrations, err := activityRegistrations(configuration{Descriptor: definition.WorkerDescriptor{Operations: []string{"github.ci.inspect"}}, GitHub: &githubci.Activities{}})
	require.NoError(t, err)
	require.Len(t, registrations, 1)
	require.Equal(t, "InspectGitHubCIV1", registrations[0].Name)
}

func TestNonAgentWorkerNeedsNoHarnessConfiguration(t *testing.T) {
	root := t.TempDir()
	blockedStore := filepath.Join(root, "not-a-directory")
	require.NoError(t, os.WriteFile(blockedStore, []byte("unused"), 0600))
	t.Setenv("WORKER_ID", "github")
	t.Setenv("FACTORY_CONFIG", "../../config/factory.yaml")
	t.Setenv("ARTIFACT_DIR", blockedStore)
	t.Setenv("AGENT_BACKEND", "unsupported-on-purpose")
	t.Setenv("CODEX_API_KEY", "")
	config, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if config.Descriptor.ID != "github" || config.Workspaces != nil || config.Agent != nil {
		t.Fatalf("CI worker loaded agent dependencies: %+v", config)
	}
	require.Nil(t, config.Receipts)
}

func TestAgentWorkerNeedsNoPersonaConfiguration(t *testing.T) {
	root := t.TempDir()
	descriptor := "queue: investigate\nrevision: '1'\nworkspace_group: investigation-files\noperations: [agent.implement, agent.review, agent.report]\n"
	if err := os.WriteFile(filepath.Join(root, "factory.yaml"), []byte("schema_version: 1\nworkers:\n  investigator:\n    "+strings.ReplaceAll(strings.TrimSpace(descriptor), "\n", "\n    ")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WORKER_ID", "investigator")
	t.Setenv("FACTORY_CONFIG", filepath.Join(root, "factory.yaml"))
	t.Setenv("WORKFLOW_TEMPLATE_DIR", filepath.Join(root, "nonexistent"))
	t.Setenv("WORKSPACE_ROOT", filepath.Join(root, "workspaces"))
	t.Setenv("ARTIFACT_DIR", filepath.Join(root, "artifacts"))
	t.Setenv("AGENT_BACKEND", "mock")
	c, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if c.Agent == nil || c.Workspaces.Group() != "investigation-files" {
		t.Fatal("agent worker failed to use its configured workspace group")
	}
	require.NotNil(t, c.CodeVisit.Client)
}

func TestWorkerRejectsUnknownIdentity(t *testing.T) {
	t.Setenv("WORKER_ID", "missing")
	t.Setenv("FACTORY_CONFIG", "../../config/factory.yaml")
	if _, err := loadConfig(); err == nil {
		t.Fatal("accepted unknown worker")
	}
}

func TestWorkerPrivateReceipts(t *testing.T) {
	root := t.TempDir()
	t.Setenv("WORKER_ID", "development")
	t.Setenv("FACTORY_CONFIG", "../../config/factory.yaml")
	t.Setenv("WORKSPACE_ROOT", root)
	t.Setenv("ARTIFACT_DIR", filepath.Join(root, "api-only"))
	t.Setenv("AGENT_BACKEND", "mock")
	t.Setenv("API_SERVICE_URL", "")
	t.Setenv("API_SERVICE_TOKEN", "")
	c, err := loadConfig()
	require.NoError(t, err)
	inv := stepcontract.Invocation{ExecutionID: "job", StepID: "step", Visit: 1, WorkerID: "development"}
	require.NoError(t, c.Receipts.SaveReceipt(context.Background(), inv, "digest", map[string]string{"status": "done"}))
	_, err = os.Stat(filepath.Join(root, "executions", "job", "development", "receipts", "step", "1.json"))
	require.NoError(t, err)
	require.NotNil(t, c.Receipts)
	require.Same(t, c.Receipts, c.CodeVisit.Receipts)
}
func TestAgentWorkerUsesPairedPublisherSettingsAndCapture(t *testing.T) {
	root := t.TempDir()
	t.Setenv("WORKER_ID", "development")
	t.Setenv("FACTORY_CONFIG", "../../config/factory.yaml")
	t.Setenv("WORKSPACE_ROOT", root)
	t.Setenv("ARTIFACT_DIR", "")
	t.Setenv("AGENT_BACKEND", "")
	t.Setenv("ANTHROPIC_API_KEY", "test")
	t.Setenv("API_SERVICE_URL", "")
	t.Setenv("API_SERVICE_TOKEN", "token")
	_, err := loadConfig()
	require.ErrorContains(t, err, "configured together")
	t.Setenv("API_SERVICE_URL", "http://api:8000")
	c, err := loadConfig()
	require.NoError(t, err)
	require.NotNil(t, c.Publisher)
	runtime, err := startCapture(context.Background(), &c)
	require.NoError(t, err)
	require.NotNil(t, runtime)
	require.NotNil(t, c.Agent.Capture)
	require.NoError(t, runtime.Close())
}

func TestWorkerCaptureLivesInTransferableExecution(t *testing.T) {
	root := t.TempDir()
	t.Setenv("WORKER_ID", "development")
	t.Setenv("FACTORY_CONFIG", "../../config/factory.yaml")
	t.Setenv("WORKSPACE_ROOT", root)
	t.Setenv("HISTORY_OUTBOX_DIR", "")
	t.Setenv("AGENT_BACKEND", "mock")
	t.Setenv("API_SERVICE_URL", "http://127.0.0.1:1")
	t.Setenv("API_SERVICE_TOKEN", "test")
	c, err := loadConfig()
	require.NoError(t, err)
	runtime, err := startCapture(context.Background(), &c)
	require.NoError(t, err)
	session, err := c.Agent.Capture.Begin(context.Background(), capture.SessionInput{
		Correlation: events.Correlation{ExecutionID: "job"}, Directory: t.TempDir(), Prompt: "task",
	})
	require.NoError(t, err)
	code := 0
	session.ProcessExited(&code, nil)
	session.Finish()
	require.NoError(t, runtime.Close())
	box, err := capture.OpenOutbox(filepath.Join(root, "executions", "job", "development", "history-outbox"), 1048576)
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(box.Close) // Best-effort cleanup.
	records, err := box.Pending(context.Background(), 128, 4194304)
	require.NoError(t, err)
	require.NotEmpty(t, records)
	for _, record := range records {
		require.Equal(t, "job", record.ExecutionID)
	}
}
