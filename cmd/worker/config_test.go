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
	descriptor := filepath.Join(root, "github.yaml")
	os.WriteFile(descriptor, []byte("id: github\nqueue: factory-v1-github\nrevision: '1'\noperations: [github.ci.inspect]\n"), 0600)
	t.Setenv("WORKER_DESCRIPTOR_FILE", descriptor)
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

func TestPRWorkersNeedNoHarness(t *testing.T) {
	for _, ops := range []string{"[github.pr.create]", "[github.pr.create, github.ci.inspect]"} {
		t.Run(ops, func(t *testing.T) {
			root := t.TempDir()
			file := filepath.Join(root, "github.yaml")
			os.WriteFile(file, []byte("id: github\nqueue: github\nrevision: '1'\noperations: "+ops+"\n"), 0600)
			t.Setenv("WORKER_DESCRIPTOR_FILE", file)
			t.Setenv("ARTIFACT_DIR", filepath.Join(root, "artifacts"))
			t.Setenv("AGENT_BACKEND", "unsupported")
			c, err := loadConfig()
			if err != nil {
				t.Fatal(err)
			}
			if c.Agent != nil || c.Workspaces != nil {
				t.Fatal("loaded agent dependencies")
			}
		})
	}
}
