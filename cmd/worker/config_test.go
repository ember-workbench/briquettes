package main

import (
	"context"
	"os"
	"path/filepath"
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
	t.Setenv("WORKER_DIR", "../../config/workers")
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
	require.Nil(t, config.Artifacts)
}

func TestAgentWorkerNeedsNoPersonaConfiguration(t *testing.T) {
	root := t.TempDir()
	descriptor := "queue: investigate\nrevision: '1'\nworkspace_owner: investigation-files\noperations: [agent.run]\n"
	if err := os.WriteFile(filepath.Join(root, "investigator.yaml"), []byte(descriptor), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WORKER_ID", "investigator")
	t.Setenv("WORKER_DIR", root)
	t.Setenv("WORKFLOW_DIR", filepath.Join(root, "nonexistent"))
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
	_, err := fn(context.Background(), githubci.Input{Invocation: execution.Invocation{JobID: "job", StepID: "checks", Visit: 1, WorkerID: "coder", WorkerRevision: "1"}})
	if err == nil || calls != 0 {
		t.Fatal("wrong-worker task executed")
	}
	_, err = fn(context.Background(), githubci.Input{Invocation: execution.Invocation{JobID: "job", StepID: "checks", Visit: 1, WorkerID: "github", WorkerRevision: "1", WorkflowDigest: "snapshot"}})
	if err != nil || calls != 1 {
		t.Fatal("valid task rejected", err)
	}
}

func TestWorkerRejectsUnknownIdentity(t *testing.T) {
	t.Setenv("WORKER_ID", "missing")
	t.Setenv("WORKER_DIR", "../../config/workers")
	if _, err := loadConfig(); err == nil {
		t.Fatal("accepted unknown worker")
	}
}
