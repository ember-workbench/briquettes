package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/ember-workbench/briquettes/internal/contracts"
)

func TestNonAgentWorkerNeedsNoHarnessConfiguration(t *testing.T) {
	root := t.TempDir()
	t.Setenv("WORKER_ID", "github")
	t.Setenv("WORKFLOW_DIR", "../../config/workflows")
	t.Setenv("ARTIFACT_DIR", filepath.Join(root, "artifacts"))
	t.Setenv("AGENT_BACKEND", "unsupported-on-purpose")
	t.Setenv("CODEX_API_KEY", "")
	config, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if config.Descriptor.ID != "github" || config.Workspaces != nil || config.Agent != nil {
		t.Fatalf("CI worker loaded agent dependencies: %+v", config)
	}
}

func TestAgentWorkerNeedsNoPersonaConfiguration(t *testing.T) {
	root := t.TempDir()
	flow := `schema_version: 1
name: report
start: report
outcomes: [done]
workers:
  investigator: {queue: investigate, revision: '1', workspace_owner: investigation-files}
defaults: {on_limit: 'end:done'}
steps:
- id: report
  operation: agent.run
  worker: investigator
  with: {result_contract: {value: report}, task: {value: Investigate}}
  routes: {completed: 'end:done'}
`
	if err := os.WriteFile(filepath.Join(root, "flow.yaml"), []byte(flow), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WORKER_ID", "investigator")
	t.Setenv("WORKFLOW_DIR", root)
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
}

func TestWorkerRejectsWrongInvocation(t *testing.T) {
	descriptor := contracts.WorkerDescriptor{ID: "github", Revision: "1"}
	calls := 0
	fn := guard(descriptor, func(context.Context, contracts.CIInput) (contracts.CIResult, error) {
		calls++
		return contracts.CIResult{Outcome: "pending"}, nil
	})
	_, err := fn(context.Background(), contracts.CIInput{Invocation: contracts.Invocation{JobID: "job", StepID: "checks", Visit: 1, WorkerID: "coder", WorkerRevision: "1"}})
	if err == nil || calls != 0 {
		t.Fatal("wrong-worker task executed")
	}
	_, err = fn(context.Background(), contracts.CIInput{Invocation: contracts.Invocation{JobID: "job", StepID: "checks", Visit: 1, WorkerID: "github", WorkerRevision: "1", WorkflowDigest: "snapshot"}})
	if err != nil || calls != 1 {
		t.Fatal("valid task rejected", err)
	}
}

func TestWorkerRejectsUnknownIdentity(t *testing.T) {
	t.Setenv("WORKER_ID", "missing")
	t.Setenv("WORKFLOW_DIR", "../../config/workflows")
	if _, err := loadConfig(); err == nil {
		t.Fatal("accepted unknown worker")
	}
}
