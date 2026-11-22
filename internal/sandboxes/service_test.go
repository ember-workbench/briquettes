package sandboxes

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/sandboxexec"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

type testResolver struct {
	binding Binding
	err     error
}

func (r testResolver) ResolveSandbox(context.Context, workitems.Attribution) (Binding, error) {
	return r.binding, r.err
}

type testRuntime struct {
	id, workspace, operation string
	input                    json.RawMessage
	calls                    int
	expires                  time.Time
}

func (r *testRuntime) Get(context.Context, string) (RuntimeSandbox, error) {
	return RuntimeSandbox{State: "ready", ExpiresAt: r.expires}, nil
}
func (r *testRuntime) ExecuteTool(_ context.Context, id, workspace, operation string, input json.RawMessage) (string, error) {
	r.calls++
	r.id = id
	r.workspace = workspace
	r.operation = operation
	r.input = input
	return "readable result", nil
}
func TestScopedExecutionUsesAssignedCheckout(t *testing.T) {
	r := &testRuntime{expires: time.Now().Add(time.Hour)}
	for _, id := range []string{"first", "second"} {
		s := &Service{Runtime: r, Resolver: testResolver{binding: Binding{SandboxID: id, CheckoutPath: "/data/workspace/repository", Status: "ready"}}}
		result, err := s.Execute(t.Context(), sandboxexec.ReadFile, json.RawMessage(`{"file_path":"README.md"}`), workitems.Attribution{})
		require.NoError(t, err)
		require.Equal(t, "readable result", result)
		require.Equal(t, id, r.id)
		require.Equal(t, "/data/workspace/repository", r.workspace)
		require.Equal(t, "read_file", r.operation)
	}
	s := &Service{Runtime: r, Resolver: testResolver{err: workitems.ErrInvalid}}
	before := r.calls
	_, err := s.Execute(t.Context(), sandboxexec.Bash, json.RawMessage(`{"command":"true"}`), workitems.Attribution{})
	require.ErrorIs(t, err, workitems.ErrInvalid)
	require.Equal(t, before, r.calls)
}
func TestExecutionRejectsUnavailableSandboxAndInvalidOperations(t *testing.T) {
	for _, status := range []string{"preparing", "failed", "expired", "ready"} {
		r := &testRuntime{expires: time.Now().Add(-time.Hour)}
		s := &Service{Runtime: r, Resolver: testResolver{binding: Binding{SandboxID: "box", Status: status}}}
		_, err := s.Execute(t.Context(), sandboxexec.Bash, json.RawMessage(`{"command":"true"}`), workitems.Attribution{})
		require.Error(t, err)
		require.Zero(t, r.calls)
		_, err = s.Execute(t.Context(), "start_process", json.RawMessage(`{}`), workitems.Attribution{})
		require.ErrorIs(t, err, workitems.ErrInvalid)
	}
}
