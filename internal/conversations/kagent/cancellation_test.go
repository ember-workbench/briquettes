package kagent

import (
	"context"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/stretchr/testify/require"

	provider "github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/tests/fixtures/kagenttest"
)

func TestCancelStopsActiveTaskAndSkipsTerminalTask(t *testing.T) {
	for _, state := range []a2a.TaskState{a2a.TaskStateWorking, a2a.TaskStateCompleted, a2a.TaskStateCanceled} {
		t.Run(string(state), func(t *testing.T) {
			calls := 0
			stub := &kagenttest.Agent{Task: &a2a.Task{ID: "task-1", ContextID: "session-1", Status: a2a.TaskStatus{State: state}}}
			stub.Cancel = func(_ context.Context, r *a2a.CancelTaskRequest) (*a2a.Task, error) {
				calls++
				require.Equal(t, a2a.TaskID("task-1"), r.ID)
				return &a2a.Task{ID: "task-1", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateCanceled}}, nil
			}
			connections, err := provider.NewConnections(kagenttest.Serve(t, stub))
			require.NoError(t, err)
			defer connections.Close()
			c := NewDelivery(connections.A2A())
			require.NoError(t, c.CancelRequests(t.Context(), "item-1", "session-1"))
			if state == a2a.TaskStateWorking {
				require.Equal(t, 1, calls)
			} else {
				require.Zero(t, calls)
			}
		})
	}
}

func TestCancelValidatesTaskIdentityAndProviderOutcome(t *testing.T) {
	for _, tc := range []struct {
		name, session        string
		cancelErr            error
		responseState        a2a.TaskState
		finishesDuringCancel bool
		wantErr              bool
	}{
		{name: "wrong conversation", session: "other", wantErr: true},
		{name: "provider failure", session: "session-1", cancelErr: a2a.ErrInternalError, wantErr: true},
		{name: "still active", session: "session-1", responseState: a2a.TaskStateWorking, wantErr: true},
		{name: "finished during cancel", session: "session-1", cancelErr: a2a.ErrTaskNotCancelable, finishesDuringCancel: true},
		{name: "refuses cancellation", session: "session-1", cancelErr: a2a.ErrTaskNotCancelable, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			stub := &kagenttest.Agent{Task: &a2a.Task{ID: "task-1", ContextID: tc.session, Status: a2a.TaskStatus{State: a2a.TaskStateWorking}}}
			stub.Get = func(r *a2a.GetTaskRequest) {
				require.NotNil(t, r.HistoryLength)
				require.Zero(t, *r.HistoryLength)
			}
			stub.Cancel = func(context.Context, *a2a.CancelTaskRequest) (*a2a.Task, error) {
				calls++
				if tc.finishesDuringCancel {
					stub.Task.Status.State = a2a.TaskStateCompleted
				}
				return &a2a.Task{ID: "task-1", ContextID: "session-1", Status: a2a.TaskStatus{State: tc.responseState}}, tc.cancelErr
			}
			connections, err := provider.NewConnections(kagenttest.Serve(t, stub))
			require.NoError(t, err)
			defer connections.Close()
			c := NewDelivery(connections.A2A())
			err = c.CancelRequests(t.Context(), "item-1", "session-1")
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			if tc.session == "other" {
				require.Zero(t, calls)
			}
		})
	}
}

func TestCancelRequestsPaginatesAndContinuesAfterTaskFailure(t *testing.T) {
	listed := []string{}
	canceled := []string{}
	stub := &kagenttest.Agent{}
	stub.List = func(r *a2a.ListTasksRequest) (*a2a.ListTasksResponse, error) {
		require.Equal(t, "session-1", r.ContextID)
		require.NotNil(t, r.HistoryLength)
		require.Zero(t, *r.HistoryLength)
		require.False(t, r.IncludeArtifacts)
		require.Equal(t, 100, r.PageSize)
		listed = append(listed, r.PageToken)
		tasks := []*a2a.Task{{ID: "broken", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateWorking}}}
		token := "next"
		if r.PageToken == "next" {
			tasks = []*a2a.Task{{ID: "done", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateCompleted}}, {ID: "paused", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateInputRequired}}}
			token = ""
		}
		return &a2a.ListTasksResponse{Tasks: tasks, NextPageToken: token}, nil
	}
	stub.Cancel = func(_ context.Context, r *a2a.CancelTaskRequest) (*a2a.Task, error) {
		canceled = append(canceled, string(r.ID))
		if r.ID == "broken" {
			return nil, a2a.ErrInternalError
		}
		return &a2a.Task{ID: r.ID, ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateCanceled}}, nil
	}
	connections, err := provider.NewConnections(kagenttest.Serve(t, stub))
	require.NoError(t, err)
	defer connections.Close()
	c := NewDelivery(connections.A2A())
	require.Error(t, c.CancelRequests(t.Context(), "item-1", "session-1"))
	require.Equal(t, []string{"", "next"}, listed)
	require.Equal(t, []string{"broken", "paused"}, canceled)
}

func TestCancelRequestsSlowTasksDoNotBlockHealthyTasks(t *testing.T) {
	healthy := make(chan struct{})
	stub := &kagenttest.Agent{}
	stub.List = func(*a2a.ListTasksRequest) (*a2a.ListTasksResponse, error) {
		return &a2a.ListTasksResponse{Tasks: []*a2a.Task{
			{ID: "slow-1", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateWorking}},
			{ID: "slow-2", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateWorking}},
			{ID: "healthy", ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateWorking}},
		}}, nil
	}
	stub.Cancel = func(ctx context.Context, r *a2a.CancelTaskRequest) (*a2a.Task, error) {
		if r.ID == "healthy" {
			close(healthy)
		} else {
			select {
			case <-healthy:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return &a2a.Task{ID: r.ID, ContextID: "session-1", Status: a2a.TaskStatus{State: a2a.TaskStateCanceled}}, nil
	}
	connections, err := provider.NewConnections(kagenttest.Serve(t, stub))
	require.NoError(t, err)
	defer connections.Close()
	c := NewDelivery(connections.A2A())
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	require.NoError(t, c.CancelRequests(ctx, "item-1", "session-1"))
	select {
	case <-healthy:
	default:
		t.Fatal("healthy task was never canceled")
	}
}
