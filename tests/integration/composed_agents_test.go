package integration

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/agent"
	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/harness"
	"github.com/ember-workbench/briquettes/internal/workflows/agentinvocation"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/report"
)

func TestDifferentNativeHarnessesSharePreparedWorkspace(t *testing.T) {
	f := newWorkspaceGitFixture(t)
	prepared := f.prepare(t, "working", 1)
	binaries := t.TempDir()
	codex := `#!/bin/sh
set -eu
cat > codex-prompt
printf 'uncommitted agent work' > shared-file
answer=''
while [ "$#" -gt 0 ]; do
 if [ "$1" = '--output-last-message' ]; then shift; answer=$1; fi
 shift
done
printf '%s' '{"code":"completed","summary":"codex completed","report":"Initial findings"}' > "$answer"
`
	claude := `#!/bin/sh
set -eu
test "$(cat shared-file)" = 'uncommitted agent work'
cat > claude-prompt
printf '%s\n' '{"type":"result","is_error":false,"structured_output":{"code":"completed","summary":"claude completed","report":"Follow-up findings"}}'
`
	require.NoError(t, os.WriteFile(filepath.Join(binaries, "codex"), []byte(codex), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(binaries, "claude"), []byte(claude), 0700))
	t.Setenv("PATH", binaries+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("MODEL_KEY", "synthetic")
	native, err := harness.New(harness.Config{})
	require.NoError(t, err)
	activity := &report.Activities{
		Agent:      &agentinvocation.Briquettes{Executor: &agent.Executor{Harness: native}},
		Workspaces: f.activities.Workspaces,
		Receipts:   f.activities.Receipts,
		Publisher:  f.activities.Receipts.(*artifact.Store),
	}
	for _, backend := range []string{"codex", "claude"} {
		inv := workspaceInvocation("investigate-"+backend, 1)
		input := report.Input{
			Invocation: inv, Workspace: prepared.Workspace,
			TaskTitle:    "Investigate the prepared source",
			Instructions: "Follow this workflow's task instructions.",
			Runtime: &agentconfig.Runtime{
				Harness: backend, HarnessName: backend + "-configured", Model: "test-model",
				Instructions: "Apply the reusable agent role instructions.",
				Provider:     agentconfig.Provider{URL: "https://model.example/v1", APIKeyEnv: "MODEL_KEY"},
			},
		}
		result, err := activity.Report(context.Background(), input)
		require.NoError(t, err)
		require.Equal(t, backend+" completed", result.Summary)
		require.Equal(t, prepared.Workspace, result.Workspace)
		prompt, err := os.ReadFile(filepath.Join(f.path(t, prepared.Workspace), backend+"-prompt"))
		require.NoError(t, err)
		require.Contains(t, string(prompt), "Apply the reusable agent role instructions.")
		require.Contains(t, string(prompt), "Follow this workflow's task instructions.")
		recovered, err := activity.Report(context.Background(), input)
		require.NoError(t, err)
		require.Equal(t, result, recovered)
	}
	require.Equal(t, prepared.Candidate.Commit, f.git(f.path(t, prepared.Workspace), "rev-parse", "HEAD"))
}
