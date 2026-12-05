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
	liveState, liveOperation string
	reads                    int
}

func (r *testRuntime) Get(context.Context, string) (RuntimeSandbox, error) {
	r.reads++
	state := r.liveState
	if state == "" {
		state = "ready"
	}
	return RuntimeSandbox{State: state, Operation: r.liveOperation, ExpiresAt: r.expires}, nil
}

func TestSnapshotReportsLifecycleAndExplainsAvailabilityErrors(t *testing.T) {
	for _, tc := range []struct {
		name, recorded, live, operation, wantStatus, wantError string
		expired                                                bool
	}{
		{name: "preparing", recorded: "preparing", wantStatus: "preparing"},
		{name: "prepared", recorded: "prepared", wantStatus: "prepared"},
		{name: "deleting", recorded: "deleting", wantStatus: "deleting"},
		{name: "deleted", recorded: "deleted", wantStatus: "deleted"},
		{name: "error", recorded: "error", wantStatus: "error", wantError: "Preparation failed."},
		{name: "expired", recorded: "prepared", expired: true, wantStatus: "error", wantError: "Sandbox expired."},
		{name: "unavailable", recorded: "prepared", live: "failed", wantStatus: "error", wantError: "Sandbox runtime is unavailable."},
		{name: "operation pending", recorded: "prepared", operation: "pending", wantStatus: "error", wantError: "Sandbox runtime is unavailable."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			expires := time.Now().Add(time.Hour)
			if tc.expired {
				expires = time.Now().Add(-time.Hour)
			}
			runtime := &testRuntime{expires: expires, liveState: tc.live, liveOperation: tc.operation}
			binding := Binding{SandboxID: "box", Status: tc.recorded, ExpiresAt: &expires}
			if tc.recorded == "error" {
				binding.Error = "Preparation failed."
			}
			service := &Service{Runtime: runtime, Resolver: testResolver{binding: binding}}
			got, err := service.GetSandbox(t.Context(), workitems.Attribution{})
			require.NoError(t, err)
			require.Equal(t, tc.wantStatus, got.Status)
			require.Equal(t, tc.wantError, got.Error)
			require.Equal(t, &expires, got.ExpiresAt)
			if tc.recorded != "prepared" {
				require.Zero(t, runtime.reads, "recorded lifecycle must not be overwritten by provider readiness")
			}
		})
	}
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
		s := &Service{Runtime: r, Resolver: testResolver{binding: Binding{SandboxID: id, CheckoutPath: "/data/workspace/repository", Status: "prepared"}}}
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
	for _, status := range []string{"preparing", "error", "deleting", "deleted", "prepared"} {
		r := &testRuntime{expires: time.Now().Add(-time.Hour)}
		s := &Service{Runtime: r, Resolver: testResolver{binding: Binding{SandboxID: "box", Status: status}}}
		_, err := s.Execute(t.Context(), sandboxexec.Bash, json.RawMessage(`{"command":"true"}`), workitems.Attribution{})
		require.Error(t, err)
		require.Zero(t, r.calls)
		_, err = s.Execute(t.Context(), "start_process", json.RawMessage(`{}`), workitems.Attribution{})
		require.ErrorIs(t, err, workitems.ErrInvalid)
	}
}
