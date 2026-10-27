package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ember-workbench/briquettes/internal/definition"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/githubci"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/worker"
)

type recordingWorker struct {
	worker.Worker
	names []string
}

func (w *recordingWorker) RegisterActivityWithOptions(_ any, options activity.RegisterOptions) {
	w.names = append(w.names, options.Name)
}

func TestCIActivityHasSingleRegistration(t *testing.T) {
	w := &recordingWorker{}
	err := registerActivities(w, configuration{Descriptor: definition.WorkerDescriptor{Operations: []string{"github.ci.inspect"}}, GitHub: &githubci.Activities{}})
	require.NoError(t, err)
	require.Equal(t, []string{"InspectGitHubCIV1"}, w.names)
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
	descriptor := "queue: investigate\nrevision: '1'\nworkspace_owner: investigation-files\noperations: [agent.run]\n"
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
	if c.Agent == nil || c.Workspaces.Owner() != "investigation-files" {
		t.Fatal("agent worker failed to use its configured workspace owner")
	}
	require.Same(t, c.Git.Client, c.Agent.Checkouts)
}

func TestWorkerRejectsWrongInvocation(t *testing.T) {
	descriptor := definition.WorkerDescriptor{ID: "github", Revision: "1"}
	calls := 0
	fn := guard(descriptor, nil, func(context.Context, githubci.Input) (githubci.Result, error) {
		calls++
		return githubci.Result{Outcome: "pending"}, nil
	})
	_, err := fn(context.Background(), githubci.Input{Invocation: execution.Invocation{RunID: "job", StepID: "checks", Visit: 1, WorkerID: "coder", WorkerRevision: "1"}})
	if err == nil || calls != 0 {
		t.Fatal("wrong-worker task executed")
	}
	_, err = fn(context.Background(), githubci.Input{Invocation: execution.Invocation{RunID: "job", StepID: "checks", Visit: 1, WorkerID: "github", WorkerRevision: "1", WorkflowDigest: "snapshot"}})
	if err != nil || calls != 1 {
		t.Fatal("valid task rejected", err)
	}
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
	t.Setenv("WORKER_ID", "coder")
	t.Setenv("FACTORY_CONFIG", "../../config/factory.yaml")
	t.Setenv("WORKSPACE_ROOT", root)
	t.Setenv("ARTIFACT_DIR", "")
	t.Setenv("AGENT_BACKEND", "mock")
	t.Setenv("API_SERVICE_URL", "")
	t.Setenv("API_SERVICE_TOKEN", "")
	c, err := loadConfig()
	require.NoError(t, err)
	inv := execution.Invocation{RunID: "job", StepID: "step", Visit: 1, WorkerID: "coder"}
	require.NoError(t, c.Receipts.SaveReceipt(context.Background(), inv, "digest", map[string]string{"status": "done"}))
	_, err = os.Stat(filepath.Join(root, "receipts", "coder", "job", "receipts", "step", "1.json"))
	require.NoError(t, err)
	require.Same(t, c.Receipts, c.Agent.Receipts)
	require.Same(t, c.Receipts, c.Git.Receipts)
}
func TestClaudeUsesPairedPublisherSettingsAndCapture(t *testing.T) {
	root := t.TempDir()
	t.Setenv("WORKER_ID", "coder")
	t.Setenv("FACTORY_CONFIG", "../../config/factory.yaml")
	t.Setenv("WORKSPACE_ROOT", root)
	t.Setenv("ARTIFACT_DIR", "")
	t.Setenv("AGENT_BACKEND", "claude")
	t.Setenv("ANTHROPIC_API_KEY", "test")
	t.Setenv("API_SERVICE_URL", "")
	t.Setenv("API_SERVICE_TOKEN", "token")
	_, err := loadConfig()
	require.ErrorContains(t, err, "configured together")
	t.Setenv("API_SERVICE_URL", "http://api:8000")
	c, err := loadConfig()
	require.NoError(t, err)
	require.NotNil(t, c.Agent.Publisher)
	runtime, err := startHistory(context.Background(), &c)
	require.NoError(t, err)
	require.NotNil(t, runtime)
	require.NotNil(t, c.Agent.Capture)
	require.NoError(t, runtime.Close())
}
