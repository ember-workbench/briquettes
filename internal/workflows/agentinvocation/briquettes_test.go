package agentinvocation

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/agent"
	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workspace"
)

type suppliedInvocation func(context.Context, agent.Request) (string, error)

func (f suppliedInvocation) Invoke(ctx context.Context, r agent.Request) (string, error) {
	return f(ctx, r)
}

func TestBriquettesUsesSuppliedContractWithoutTaskFields(t *testing.T) {
	manager, err := workspace.New(t.TempDir(), "measurements")
	require.NoError(t, err)
	inv := steps.Invocation{ExecutionID: "example", StepID: "measure", Visit: 1, WorkerID: "worker", WorkerRevision: "1", WorkflowDigest: "snapshot"}
	lease, err := manager.Acquire(context.Background(), workspace.For(inv, manager.Group(), "working"))
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(lease.Close) // Best-effort cleanup.
	schema := []byte(`{"type":"number"}`)
	briquettes := Briquettes{Executor: suppliedInvocation(func(_ context.Context, r agent.Request) (string, error) {
		require.Equal(t, "Measure the supplied sample.", r.Prompt)
		require.Equal(t, schema, r.Schema)
		require.Equal(t, lease.Path(), r.Directory)
		return "3.5", nil
	})}
	rejected := errors.New("sample outside range")
	accepted := false
	err = briquettes.Invoke(context.Background(), lease, Call{Invocation: inv, Input: map[string]int{"sample": 4}, Prompt: "Measure the supplied sample.", Schema: schema}, func(response string) error {
		require.Equal(t, "3.5", response)
		accepted = true
		return rejected
	})
	require.True(t, accepted)
	require.ErrorIs(t, err, rejected)
}

func TestBriquettesComposesReusableInstructionsWithTypedTask(t *testing.T) {
	manager, err := workspace.New(t.TempDir(), "development")
	require.NoError(t, err)
	inv := steps.Invocation{ExecutionID: "job", StepID: "implement", Visit: 1, WorkerID: "development"}
	lease, err := manager.Acquire(context.Background(), workspace.For(inv, manager.Group(), "working"))
	require.NoError(t, err)
	defer func(close func() error) { _ = close() }(lease.Close) // Best-effort cleanup.
	briquettes := Briquettes{Executor: suppliedInvocation(func(_ context.Context, request agent.Request) (string, error) {
		require.Contains(t, request.Prompt, "Agent instructions:\nPrefer focused changes.")
		require.Contains(t, request.Prompt, "Typed task: fix the parser. Leave changes uncommitted.")
		require.Equal(t, []byte(`{"type":"number"}`), request.Schema)
		return "1", nil
	})}
	err = briquettes.Invoke(context.Background(), lease, Call{
		Invocation: inv,
		Runtime:    &agentconfig.Runtime{Instructions: "Prefer focused changes."},
		Prompt:     "Typed task: fix the parser. Leave changes uncommitted.",
		Schema:     []byte(`{"type":"number"}`),
	}, func(string) error { return nil })
	require.NoError(t, err)
}
