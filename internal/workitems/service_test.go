package workitems

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/jobs"
)

const exampleConfig = `repositories:
  demo:
    url: https://github.com/example/demo.git
    team: delivery
teams:
  delivery:
    name: Delivery
    foreman: foreman
    experts:
      spec:
        description: Clarify the requirements.
`

func TestResolveFreezesRepositoryBinding(t *testing.T) {
	cfg, err := config.Load(strings.NewReader(exampleConfig))
	if err != nil {
		t.Fatal(err)
	}
	item, err := resolve(cfg, Creation{Title: "Summarize", Description: "Describe the change.", Repository: "demo"})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Repositories["demo"] = config.RepositoryConfig{URL: "https://github.com/example/other.git"}
	if item.Repository.Name != "demo" || item.Repository.URL != "https://github.com/example/demo.git" || item.Repository.BaseBranch != "main" {
		t.Fatalf("binding changed: %+v", item.Repository)
	}
}

func TestResolveRejectsUnknownRepository(t *testing.T) {
	cfg, err := config.Load(strings.NewReader(exampleConfig))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := resolve(cfg, Creation{Title: "Task", Description: "Description", Repository: "missing"}); err == nil {
		t.Fatal("unknown repository accepted")
	}
}

// itemStore retains one reservation and its effects across service retries.
type itemStore struct {
	Repository
	item          WorkItem
	requestID     RequestID
	allocations   []string
	allocationErr error
	queued        []jobs.Args
	closures      int
	cleanups      []ID
}

func (r *itemStore) Begin(ctx context.Context) (context.Context, error) { return ctx, nil }
func (r *itemStore) BeginWorkItem(ctx context.Context, id ID) (context.Context, bool, error) {
	if id != r.item.ID {
		return nil, false, apperr.ErrNotFound
	}
	return ctx, r.item.Open(), nil
}
func (r *itemStore) Commit(context.Context) error { return nil }
func (r *itemStore) Rollback(context.Context)     {}

func (r *itemStore) GetOrCreate(context.Context, actors.Actor) (actors.ID, error) { return 1, nil }

func (r *itemStore) Create(_ context.Context, _ actors.ID, requestID RequestID, item WorkItem, team TeamAssignment) (bool, error) {
	if r.item.ID != "" {
		return false, nil
	}
	r.item, r.requestID = item, requestID
	r.item.Foreman = Session{ExpertID: team.Foreman}
	return true, nil
}
func (r *itemStore) GetByRequest(_ context.Context, _, _ string, requestID RequestID) (WorkItem, error) {
	if r.requestID != requestID {
		return WorkItem{}, apperr.ErrNotFound
	}
	return r.item, nil
}

func (r *itemStore) CreateSession(_ context.Context, target config.AgentRef, key string) (string, error) {
	r.allocations = append(r.allocations, target.Name+"/"+key)
	return "session", r.allocationErr
}

func (r *itemStore) GetReservation(context.Context, ID) (WorkItem, error) { return r.item, nil }

func (r *itemStore) UpdateSession(_ context.Context, _ ID, session, _ string) error {
	r.item.Foreman.SessionID = session
	return nil
}

func (r *itemStore) UpdateStatus(_ context.Context, _ ID, status, summary string, _ actors.ID) error {
	r.closures++
	r.item.Status, r.item.Summary = status, summary

	return nil
}

func (r *itemStore) Insert(_ context.Context, job jobs.Args) error {
	r.queued = append(r.queued, job)
	return nil
}

type sandboxStore struct {
	Sandboxes
	items *itemStore
}

func (s sandboxStore) RequestCleanup(_ context.Context, id ID) error {
	s.items.cleanups = append(s.items.cleanups, id)
	return nil
}
func newItemService(t *testing.T) (*Service, *itemStore, *config.Config) {
	t.Helper()
	cfg, err := config.Load(strings.NewReader(exampleConfig))
	require.NoError(t, err)
	r := &itemStore{}
	return NewService(Dependencies{Config: cfg, Transactions: r, Actors: r, Repository: r, Client: r, Queue: r, Sandboxes: sandboxStore{items: r}}), r, cfg
}

func TestCreateWorkItemRecoversReservation(t *testing.T) {
	t.Parallel()
	s, r, cfg := newItemService(t)
	ctx := actors.WithActor(t.Context(), actors.Actor{ID: "user", Name: "Alex", Issuer: "test"})
	req := CreateRequest{RequestID: "request", Creation: Creation{Title: "Review", Description: "Review change", Repository: "demo"}}
	r.allocationErr = errors.New("reply lost")
	_, err := s.CreateWorkItem(ctx, req)
	require.ErrorIs(t, err, apperr.ErrUnavailable)
	require.ErrorIs(t, err, r.allocationErr)
	id := r.item.ID
	require.NotEmpty(t, id)
	require.Empty(t, r.item.Foreman.SessionID)

	r.allocationErr = nil
	item, err := s.CreateWorkItem(ctx, req)
	require.NoError(t, err)
	require.Equal(t, id, item)
	require.Equal(t, Session{ExpertID: "foreman", SessionID: "session"}, r.item.Foreman)
	require.Equal(t, "open", r.item.Status)
	delete(cfg.Repositories, "demo")
	retry, err := s.CreateWorkItem(ctx, req)
	require.NoError(t, err)
	require.Equal(t, item, retry)
	req.Title = "Different"
	_, err = s.CreateWorkItem(ctx, req)
	require.ErrorIs(t, err, ErrCreationConflict)
	req.RequestID = "another"
	_, err = s.CreateWorkItem(ctx, req)
	require.ErrorIs(t, err, apperr.ErrInvalid)
	require.Equal(t, []string{"foreman/" + string(id), "foreman/" + string(id)}, r.allocations)
}

func TestWorkItemClosureIsFinal(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, status string
		want         []jobs.Args
	}{
		{"completion", "completed", nil},
		{"cancellation", "canceled", []jobs.Args{jobs.CancelConversations{ItemID: "item"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, r, _ := newItemService(t)
			r.item = WorkItem{ID: "item", Status: "open", Foreman: Session{ExpertID: "lead", SessionID: "session"}}
			user := actors.WithActor(t.Context(), actors.Actor{ID: "user", Name: "Alex"})
			lead := actors.WithActor(t.Context(), actors.Actor{ID: "agent", Name: "lead", Agent: &actors.AgentSession{Name: "lead", SessionID: "session"}})
			req := CompleteRequest{Summary: "Done"}
			err := s.CompleteWorkItem(user, "item", req)
			require.ErrorIs(t, err, apperr.ErrInvalid)
			require.Empty(t, r.queued)
			require.Zero(t, r.closures)
			for range 2 {
				if tc.status == "completed" {
					err := s.CompleteWorkItem(lead, "item", req)
					require.NoError(t, err)
					require.Equal(t, "Done", r.item.Summary)
				} else {
					require.NoError(t, s.CancelWorkItem(user, "item"))
				}
			}
			err = s.CompleteWorkItem(lead, "item", CompleteRequest{Summary: "Changed"})
			require.ErrorIs(t, err, apperr.ErrInvalid)
			if tc.status == "completed" {
				require.ErrorIs(t, s.CancelWorkItem(user, "item"), apperr.ErrInvalid)
			}
			require.Equal(t, tc.status, r.item.Status)
			require.Equal(t, []ID{"item"}, r.cleanups)
			require.Equal(t, 1, r.closures)
			require.ElementsMatch(t, tc.want, r.queued)
		})
	}
}
