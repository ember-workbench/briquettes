package agentinvocation

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/agent"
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
	lease, err := manager.Acquire(context.Background(), workspace.For(inv, manager.Owner()))
	require.NoError(t, err)
	defer lease.Close()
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
