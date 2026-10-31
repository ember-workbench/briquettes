package definition

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

const workspaceWorkflow = `schema_version: 1
name: example
start: write
outcomes: [done]
defaults: {on_limit: 'end:done'}
workspaces:
  working: {worker: development}
  clean: {worker: development}
steps:
  - id: write
    type: agent.implement
    agent: implementer
    workspace: working
    conversation: resume
    routes: {completed: inspect}
  - id: inspect
    type: agent.implement
    agent: implementer
    workspace: clean
    routes: {completed: external}
  - id: external
    type: fixture.external
    worker: github
    routes: {completed: 'end:done'}
`

func workspaceRegistry(t *testing.T) *steps.Registry {
	t.Helper()
	descriptor := func(operation string, files, agent bool) steps.Descriptor {
		return steps.Descriptor{Type: operation, Contract: steps.Contract{
			RequiresWorkspace: files, AcceptsAgentSettings: agent, Outcomes: []string{"completed"},
		}, Input: func(steps.Invocation, map[string]json.RawMessage) (any, error) { return struct{}{}, nil }}
	}
	r, err := steps.NewRegistry(descriptor("agent.implement", true, true), descriptor("fixture.external", false, false))
	require.NoError(t, err)
	return r
}

func TestWorkspaceWorkerResolution(t *testing.T) {
	d, err := Parse([]byte(workspaceWorkflow))
	require.NoError(t, err)
	require.Equal(t, "development", d.Steps[0].Worker)
	require.Equal(t, "development", d.Steps[1].Worker)
	require.Equal(t, "github", d.Steps[2].Worker)
	raw, err := json.Marshal(d)
	require.NoError(t, err)
	var wire struct {
		Steps []struct {
			Conversation string `json:"conversation"`
		} `json:"steps"`
	}
	require.NoError(t, json.Unmarshal(raw, &wire))
	require.Equal(t, "resume", wire.Steps[0].Conversation)
	require.Equal(t, "fresh", wire.Steps[1].Conversation)
	require.Empty(t, wire.Steps[2].Conversation)
	workers := map[string]WorkerDescriptor{
		"development": {WorkspaceGroup: "development", Operations: []string{"agent.implement"}},
		"github":      {Operations: []string{"fixture.external"}},
	}
	require.NoError(t, Validate(d, workers, workspaceRegistry(t)))

	matching := strings.Replace(workspaceWorkflow, "workspace: working", "workspace: working\n    worker: development", 1)
	_, err = Parse([]byte(matching))
	require.NoError(t, err)
}

func TestWorkspaceAndConversationValidation(t *testing.T) {
	for name, change := range map[string][2]string{
		"unknown workspace":      {"workspace: working", "workspace: missing"},
		"conflicting worker":     {"workspace: working", "workspace: working\n    worker: github"},
		"invalid conversation":   {"conversation: resume", "conversation: latest"},
		"invalid workspace name": {"working: {worker", "../working: {worker"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(strings.Replace(workspaceWorkflow, change[0], change[1], 1)))
			require.Error(t, err)
		})
	}
	d, err := Parse([]byte(workspaceWorkflow))
	require.NoError(t, err)
	workers := map[string]WorkerDescriptor{
		"development": {WorkspaceGroup: "files", Operations: []string{"agent.implement"}},
		"github":      {Operations: []string{"fixture.external"}},
	}
	t.Run("missing workspace", func(t *testing.T) {
		copy, err := Parse([]byte(strings.Replace(workspaceWorkflow, "workspace: working", "worker: development", 1)))
		require.NoError(t, err)
		require.Error(t, Validate(copy, workers, workspaceRegistry(t)))
	})
	t.Run("conversation on non-agent", func(t *testing.T) {
		copy, err := Parse([]byte(strings.Replace(workspaceWorkflow, "worker: github\n", "worker: github\n    conversation: resume\n", 1)))
		require.NoError(t, err)
		require.Error(t, Validate(copy, workers, workspaceRegistry(t)))
	})
	t.Run("worker cannot run operation", func(t *testing.T) {
		workers["development"] = WorkerDescriptor{WorkspaceGroup: "files", Operations: []string{"fixture.external"}}
		require.Error(t, Validate(d, workers, workspaceRegistry(t)))
	})
}

func TestWorkspaceGroupsCannotClaimIndependentWorkers(t *testing.T) {
	text := strings.Replace(workspaceWorkflow, "clean: {worker: development}", "clean: {worker: security}", 1)
	d, err := Parse([]byte(text))
	require.NoError(t, err)
	workers := map[string]WorkerDescriptor{
		"development": {WorkspaceGroup: "shared", Operations: []string{"agent.implement"}},
		"security":    {WorkspaceGroup: "shared", Operations: []string{"agent.implement"}},
		"github":      {Operations: []string{"fixture.external"}},
	}
	require.ErrorContains(t, Validate(d, workers, workspaceRegistry(t)), "cannot share workspace group")
	workers["security"] = WorkerDescriptor{WorkspaceGroup: "security", Operations: []string{"agent.implement"}}
	require.NoError(t, Validate(d, workers, workspaceRegistry(t)))
}
