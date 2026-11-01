package implement

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/harness"
	"github.com/ember-workbench/briquettes/internal/workflows/agentinvocation"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

type fakeHarness struct {
	requests []harness.Request
	fail     bool
	response string
	seen     map[string]bool
}

func (f *fakeHarness) Run(_ context.Context, r harness.Request) (string, error) {
	f.requests = append(f.requests, r)
	data, _ := os.ReadFile(filepath.Join(r.Repo, "partial.txt"))
	if f.seen[r.Repo] && string(data) != "unfinished" {
		return "", errors.New("partial work lost")
	}
	if f.seen == nil {
		f.seen = map[string]bool{}
	}
	f.seen[r.Repo] = true
	if err := os.WriteFile(filepath.Join(r.Repo, "partial.txt"), []byte("unfinished"), 0600); err != nil {
		return "", err
	}

	if f.fail {
		f.fail = false
		return "", errors.New("interrupted")
	}
	if f.response != "" {
		return f.response, nil
	}
	return `{"code":"completed","summary":"implemented","commit_title":"fix: task"}`, nil
}

func agentFixture(t *testing.T) (*Activities, *fakeHarness, Input) {
	t.Helper()
	manager, _ := workspace.New(t.TempDir(), "coder")
	store, _ := artifact.New(t.TempDir())
	fake := &fakeHarness{}
	a := &Activities{Agent: &agentinvocation.Briquettes{Executor: &agent.Executor{Harness: fake}}, Workspaces: manager, Receipts: store}
	input := Input{ExecutionID: "job", StepID: "implement", Visit: 1, WorkerID: "coder", WorkerRevision: "1", WorkflowDigest: "flow", Instructions: "Implement", TaskTitle: "fix slugify", IssueURL: "https://trollee.example/issues/123"}
	return a, fake, input
}
