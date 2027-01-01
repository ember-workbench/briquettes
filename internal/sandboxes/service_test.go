package sandboxes

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/jobs"
	"github.com/ember-workbench/briquettes/internal/sandboxes/sandboxexec"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

type testStore struct {
	Store
	binding Binding
	err     error
}

func (r testStore) GetBySession(context.Context, string) (Binding, error) {
	return r.binding, r.err
}

type testClient struct {
	Client
	id, workspace, operation string
	input                    json.RawMessage
	calls                    int
	expires                  time.Time
	liveState, liveOperation string
	reads                    int
}

func (r *testClient) Get(context.Context, string) (RuntimeSandbox, error) {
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
			runtime := &testClient{expires: expires, liveState: tc.live, liveOperation: tc.operation}
			binding := Binding{SandboxID: "box", Status: Status(tc.recorded), ExpiresAt: &expires}
			if tc.recorded == "error" {
				binding.Error = "Preparation failed."
			}
			service := NewService(Dependencies{Client: runtime, Repository: testStore{binding: binding}})
			got, err := service.GetSandbox(t.Context(), "session")
			require.NoError(t, err)
			require.Equal(t, tc.wantStatus, string(got.Status))
			require.Equal(t, tc.wantError, got.Error)
			require.Equal(t, &expires, got.ExpiresAt)
			if tc.recorded != "prepared" {
				require.Zero(t, runtime.reads, "recorded lifecycle must not be overwritten by provider readiness")
			}
		})
	}
}
func (r *testClient) ExecuteTool(_ context.Context, id, workspace, operation string, input json.RawMessage) (string, error) {
	r.calls++
	r.id = id
	r.workspace = workspace
	r.operation = operation
	r.input = input
	return "readable result", nil
}
func TestScopedExecutionUsesAssignedCheckout(t *testing.T) {
	r := &testClient{expires: time.Now().Add(time.Hour)}
	for _, id := range []string{"first", "second"} {
		s := NewService(Dependencies{Client: r, Tools: r, Repository: testStore{binding: Binding{SandboxID: ProviderID(id), CheckoutPath: "/data/workspace/repository", Status: "prepared"}}})
		result, err := s.Execute(t.Context(), sandboxexec.ReadFile, json.RawMessage(`{"file_path":"README.md"}`), "session")
		require.NoError(t, err)
		require.Equal(t, "readable result", result)
		require.Equal(t, id, r.id)
		require.Equal(t, "/data/workspace/repository", r.workspace)
		require.Equal(t, "read_file", r.operation)
	}
	s := NewService(Dependencies{Client: r, Tools: r, Repository: testStore{err: apperr.ErrInvalid}})
	before := r.calls
	_, err := s.Execute(t.Context(), sandboxexec.Bash, json.RawMessage(`{"command":"true"}`), "session")
	require.ErrorIs(t, err, apperr.ErrInvalid)
	require.Equal(t, before, r.calls)
}
func TestExecutionRejectsUnavailableSandboxAndInvalidOperations(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		remaining    time.Duration
		want         error
	}{
		// The runtime is live in the first four cases, so only the recorded status rejects them.
		{"preparing", "preparing", time.Hour, apperr.ErrInvalid},
		{"error", "error", time.Hour, apperr.ErrInvalid},
		{"deleting", "deleting", time.Hour, apperr.ErrInvalid},
		{"deleted", "deleted", time.Hour, apperr.ErrInvalid},
		{"expired", "prepared", -time.Hour, apperr.ErrUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &testClient{expires: time.Now().Add(tc.remaining)}
			s := NewService(Dependencies{Client: r, Tools: r, Repository: testStore{binding: Binding{SandboxID: "box", Status: Status(tc.status)}}})
			_, err := s.Execute(t.Context(), sandboxexec.Bash, json.RawMessage(`{"command":"true"}`), "session")
			require.ErrorIs(t, err, tc.want)
			require.Zero(t, r.calls)
		})
	}
	r := &testClient{expires: time.Now().Add(time.Hour)}
	s := NewService(Dependencies{Client: r, Tools: r, Repository: testStore{binding: Binding{SandboxID: "box", Status: StatusPrepared}}})
	_, err := s.Execute(t.Context(), "start_process", json.RawMessage(`{}`), "session")
	require.ErrorIs(t, err, apperr.ErrInvalid)
	require.Zero(t, r.calls)
}

func TestExpiredSandboxNeverAnnouncesReadiness(t *testing.T) {
	t.Parallel()
	sandbox := &Summary{Status: StatusPreparing}
	require.True(t, sandbox.SettlePreparation(""))
	now := time.Now()
	sandbox.ExpiresAt = &now
	sandbox.ExpireReadiness(now)
	require.Equal(t, "error", string(sandbox.Status))
	message, err := sandboxNotice("work", "demo", sandbox.Status)
	require.NoError(t, err)
	require.Contains(t, sandbox.Error, "expired")
	require.Contains(t, message, "Sandbox preparation failed")
}

type lifecycleStore struct {
	testStore
	closed bool
	denied error
	state  Summary
	queued []jobs.Args
}

func (r *lifecycleStore) BeginWorkItem(ctx context.Context, _ workitems.ID) (context.Context, bool, error) {
	return ctx, !r.closed, nil
}
func (r *lifecycleStore) Commit(context.Context) error { return nil }
func (r *lifecycleStore) Rollback(context.Context)     {}

func (r *lifecycleStore) AuthorizeForeman(context.Context, workitems.ID) error { return r.denied }

func (r *lifecycleStore) GetStatus(context.Context, workitems.ID) (Summary, string, error) {
	return r.state, "demo", r.err
}

func (r *lifecycleStore) UpdateStatus(_ context.Context, _ workitems.ID, state Summary) error {
	r.state = state
	return nil
}

func (r *lifecycleStore) Insert(_ context.Context, job jobs.Args) error {
	r.queued = append(r.queued, job)
	return nil
}

func TestRequestSandboxOnlyQueuesFirstPreparation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		store  lifecycleStore
		want   RequestResponse
		err    error
		queued []jobs.Args
	}{
		{name: "first request", want: RequestResponse{Status: "preparing"}, queued: []jobs.Args{jobs.PrepareSandbox{ItemID: "item"}}},
		{name: "previous failure", store: lifecycleStore{state: Summary{Status: "error", Error: "clone failed"}}, want: RequestResponse{Status: "error", Error: "clone failed"}},
		{name: "closed", store: lifecycleStore{closed: true}, err: apperr.ErrInvalid},
		{name: "unauthorized", store: lifecycleStore{denied: apperr.ErrInvalid}, err: apperr.ErrInvalid},
		{name: "no sandbox template", store: lifecycleStore{testStore: testStore{err: apperr.ErrNotFound}}, err: apperr.ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &tc.store
			s := NewService(Dependencies{Transactions: r, Repository: r, Teams: r, Queue: r})
			for range 2 {
				got, err := s.RequestSandbox(t.Context(), "item")
				require.ErrorIs(t, err, tc.err)
				require.Equal(t, tc.want, got)
			}
			require.Equal(t, tc.queued, r.queued)
			require.Equal(t, tc.want.Status, r.state.Status)
		})
	}
}

func TestRequestCleanupParticipatesWithoutStartingAnotherTransaction(t *testing.T) {
	for _, status := range []string{"", "preparing", "prepared", "error", "deleting", "deleted"} {
		t.Run(status, func(t *testing.T) {
			store := &lifecycleStore{state: Summary{Status: Status(status)}}
			service := NewService(Dependencies{Repository: store, Queue: store})
			for range 2 {
				require.NoError(t, service.RequestCleanup(t.Context(), "item"))
			}
			switch status {
			case "preparing", "prepared", "error":
				require.Equal(t, "deleting", string(store.state.Status))
				require.Equal(t, []jobs.Args{jobs.DeleteSandbox{ItemID: "item"}}, store.queued)
			default:
				require.Empty(t, store.queued)
			}
		})
	}
}
