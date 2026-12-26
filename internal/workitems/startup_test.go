package workitems

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/config"
)

type startupLock struct{}

func (startupLock) TryLock(context.Context, string, string) (func(), error) {
	return func() {}, nil
}

type sessionAllocator func(context.Context, config.AgentRef, string) (Allocation, error)

func (allocate sessionAllocator) CreateSession(ctx context.Context, agent config.AgentRef, id string) (Allocation, error) {
	return allocate(ctx, agent, id)
}

type openingSender func(context.Context, OpeningMessage) error

func (send openingSender) SendOpening(ctx context.Context, message OpeningMessage) error {
	return send(ctx, message)
}

func (store *itemStore) UpdateStartup(_ context.Context, _ ID, status Status, reason *StatusReason) error {
	store.item.Status, store.item.StatusReason = status, reason
	return nil
}

func newPendingItem(t *testing.T) (*Service, *itemStore, context.Context, ID) {
	t.Helper()
	service, store, _ := newItemService(t)
	service.deps.Locks = startupLock{}
	ctx := actors.WithActor(t.Context(), actors.Actor{ID: "user", Name: "Alex"})
	id, err := service.CreateWorkItem(ctx, CreateRequest{
		RequestID: "startup", Title: "Review", Description: "Review the change.\n", Repository: "demo",
	})
	require.NoError(t, err)
	return service, store, ctx, id
}

func TestStartupReplaysTheSameOpeningAfterLostAcceptance(t *testing.T) {
	t.Parallel()
	service, store, ctx, id := newPendingItem(t)
	service.deps.Client = sessionAllocator(func(ctx context.Context, target config.AgentRef, key string) (Allocation, error) {
		deadline, ok := ctx.Deadline()
		require.True(t, ok)
		require.LessOrEqual(t, time.Until(deadline), 30*time.Second)
		return store.CreateSession(ctx, target, key)
	})
	var sends []OpeningMessage
	service.deps.Opening = openingSender(func(ctx context.Context, message OpeningMessage) error {
		deadline, ok := ctx.Deadline()
		require.True(t, ok)
		require.LessOrEqual(t, time.Until(deadline), 30*time.Second)
		require.Equal(t, store.item.Foreman.SessionID, message.SessionID)
		require.Equal(t, "pending", string(store.item.Status))
		sends = append(sends, message)
		if len(sends) == 1 {
			return context.DeadlineExceeded
		}
		return nil
	})
	require.Error(t, service.StartForeman(ctx, string(id), false))
	require.Equal(t, "pending", string(store.item.Status))
	require.NoError(t, service.StartForeman(ctx, string(id), false))
	require.NoError(t, service.StartForeman(ctx, string(id), false))
	require.Equal(t, "open", string(store.item.Status))
	require.Nil(t, store.item.StatusReason)
	require.Equal(t, []string{"foreman/" + string(id)}, store.allocations)
	expected := OpeningMessage{SessionID: "session", MessageID: "foreman-opening-" + string(id), Text: "Review the change.\n"}
	require.Equal(t, []OpeningMessage{expected, expected}, sends)
}

func TestStartupFailurePreservesClosureSummary(t *testing.T) {
	t.Parallel()
	for _, failure := range []struct {
		name string
		err  error
		last bool
	}{
		{name: "rejected", err: apperr.ErrInvalid},
		{name: "exhausted", err: context.DeadlineExceeded, last: true},
	} {
		t.Run(failure.name, func(t *testing.T) {
			service, store, ctx, id := newPendingItem(t)
			store.item.Summary = "Retained summary"
			service.deps.Opening = openingSender(func(context.Context, OpeningMessage) error { return failure.err })
			require.NoError(t, service.StartForeman(ctx, string(id), failure.last))
			require.Equal(t, "failed", string(store.item.Status))
			require.Equal(t, "foreman_startup_failed", string(*store.item.StatusReason))
			require.Equal(t, "Retained summary", store.item.Summary)
			require.NoError(t, service.CancelWorkItem(ctx, id, "Canceled"))
			require.Equal(t, "canceled", string(store.item.Status))
		})
	}
}

func TestPendingClosureWinsOverStartupResult(t *testing.T) {
	t.Parallel()
	for _, action := range []string{"cancel before send", "cancel during send", "Foreman completes before worker records Open"} {
		t.Run(action, func(t *testing.T) {
			service, store, ctx, id := newPendingItem(t)
			store.item.Summary = ""
			sends := 0
			want := "canceled"
			service.deps.Opening = openingSender(func(_ context.Context, message OpeningMessage) error {
				sends++
				if action == "Foreman completes before worker records Open" {
					foreman := actors.WithActor(ctx, actors.Actor{
						ID: "agent", Name: "foreman", Agent: &actors.AgentSession{Name: "foreman", SessionID: message.SessionID},
					})
					require.NoError(t, service.CompleteWorkItem(foreman, id, CompleteRequest{Summary: "Done"}))
					want = "completed"
					return nil
				}
				require.NoError(t, service.CancelWorkItem(ctx, id, "Canceled"))
				return nil
			})
			if action == "cancel before send" {
				require.NoError(t, service.CancelWorkItem(ctx, id, "Canceled"))
			}
			require.NoError(t, service.StartForeman(ctx, string(id), false))
			require.Equal(t, want, string(store.item.Status))
			require.NoError(t, service.StartForeman(ctx, string(id), false))
			if action == "cancel before send" {
				require.Zero(t, sends)
			} else {
				require.Equal(t, 1, sends)
			}
		})
	}
}
