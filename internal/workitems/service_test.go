package workitems

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/agents"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/jobs"
)

type selections map[string]Selection

func (s selections) Resolve(_ context.Context, id string) (Selection, error) {
	selection, ok := s[id]
	if !ok {
		return Selection{}, apperr.ErrInvalid
	}
	return selection, nil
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

func (r *itemStore) Create(_ context.Context, _ actors.ID, requestID RequestID, item WorkItem, _ string) (bool, error) {
	if r.item.ID != "" {
		return false, nil
	}
	r.item, r.requestID = item, requestID
	return true, nil
}

func (r *itemStore) Assign(_ context.Context, _ ID, team TeamAssignment) error {
	r.item.Foreman = Session{ExpertID: team.Foreman.ID, AgentID: team.Foreman.AgentID}
	return nil
}
func (r *itemStore) GetByRequest(_ context.Context, _, _ string, requestID RequestID) (WorkItem, error) {
	if r.requestID != requestID {
		return WorkItem{}, apperr.ErrNotFound
	}
	return r.item, nil
}

func (r *itemStore) CreateSession(_ context.Context, target config.AgentRef, key string) (Allocation, error) {
	r.allocations = append(r.allocations, target.Name+"/"+key)
	return Allocation{SessionID: "session", AgentID: agents.ID{1}, PreparedRevision: "rev"}, r.allocationErr
}

func (r *itemStore) GetReservation(context.Context, ID) (WorkItem, error) { return r.item, nil }

func (r *itemStore) UpdateSession(_ context.Context, _ ID, session Session) error {
	r.item.Foreman = session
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

func (s sandboxStore) Reserve(context.Context, ID, SandboxTemplateBinding) error { return nil }

func (s sandboxStore) RequestCleanup(_ context.Context, id ID) error {
	s.items.cleanups = append(s.items.cleanups, id)
	return nil
}
func newItemService(t *testing.T) (*Service, *itemStore, selections) {
	t.Helper()
	cfg := selections{"demo": {SandboxTemplate: SandboxTemplateBinding{ID: uuid.UUID{1}, Name: "test-template"}, Repository: RepositoryBinding{ID: "demo", Name: "example/demo", URL: "https://github.com/example/demo.git", BaseBranch: "main"}, TeamID: "delivery", Team: TeamAssignment{Name: "Delivery", Foreman: ExpertAssignment{ID: "foreman", AgentID: agents.ID{1}}, Experts: []ExpertAssignment{{ID: "spec", AgentID: agents.ID{2}}}}}}
	r := &itemStore{}
	return NewService(Dependencies{Configuration: cfg, Transactions: r, Actors: r, Repository: r, Client: r, Queue: r, Sandboxes: sandboxStore{items: r}}), r, cfg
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
	require.Equal(t, Session{ExpertID: "foreman", AgentID: agents.ID{1}, SessionID: "session", PreparedRevision: "rev"}, r.item.Foreman)
	require.Equal(t, "open", r.item.Status)
	delete(cfg, "demo")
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
					require.NoError(t, s.CancelWorkItem(user, "item", ""))
				}
			}
			err = s.CompleteWorkItem(lead, "item", CompleteRequest{Summary: "Changed"})
			require.ErrorIs(t, err, apperr.ErrInvalid)
			if tc.status == "completed" {
				require.ErrorIs(t, s.CancelWorkItem(user, "item", ""), apperr.ErrConflict)
			}
			require.Equal(t, tc.status, r.item.Status)
			require.Equal(t, []ID{"item"}, r.cleanups)
			require.Equal(t, 1, r.closures)
			require.ElementsMatch(t, tc.want, r.queued)
		})
	}
}

// transactionProbe verifies service transaction ownership, not database rollback.
// Participant calls must share the context returned by Begin/BeginWorkItem.
type transactionProbe struct {
	selections selections
	*itemStore
	t      *testing.T
	failAt string
	cause  error
	calls  []string
}

type transactionProbeKey struct{}

func (p *transactionProbe) step(ctx context.Context, name string) error {
	p.t.Helper()
	require.Equal(p.t, p, ctx.Value(transactionProbeKey{}), name+" lost transaction context")
	p.calls = append(p.calls, name)
	if p.failAt == name {
		return p.cause
	}
	return nil
}

func (p *transactionProbe) Begin(ctx context.Context) (context.Context, error) {
	ctx = context.WithValue(ctx, transactionProbeKey{}, p)
	return ctx, p.step(ctx, "begin")
}

func (p *transactionProbe) BeginWorkItem(ctx context.Context, id ID) (context.Context, bool, error) {
	ctx, err := p.Begin(ctx)
	return ctx, p.item.Open(), err
}

func (p *transactionProbe) Commit(ctx context.Context) error { return p.step(ctx, "commit") }
func (p *transactionProbe) Rollback(ctx context.Context)     { _ = p.step(ctx, "rollback") }

func (p *transactionProbe) GetOrCreate(ctx context.Context, actor actors.Actor) (actors.ID, error) {
	return 1, p.step(ctx, "actor")
}

func (p *transactionProbe) Create(
	ctx context.Context,
	by actors.ID,
	requestID RequestID,
	item WorkItem,
	team string,
) (bool, error) {
	if err := p.step(ctx, "create"); err != nil {
		return false, err
	}
	return p.itemStore.Create(ctx, by, requestID, item, team)
}

func (p *transactionProbe) Resolve(ctx context.Context, id string) (Selection, error) {
	if err := p.step(ctx, "catalogue"); err != nil {
		return Selection{}, err
	}
	return p.selections.Resolve(ctx, id)
}

func (p *transactionProbe) Assign(ctx context.Context, id ID, team TeamAssignment) error {
	require.Equal(p.t, agents.ID{1}, team.Foreman.AgentID)
	require.Equal(p.t, agents.ID{2}, team.Experts[0].AgentID)
	return p.step(ctx, "assign")
}

func (p *transactionProbe) GetReservation(ctx context.Context, id ID) (WorkItem, error) {
	return p.item, p.step(ctx, "read")
}

func (p *transactionProbe) UpdateStatus(
	ctx context.Context,
	id ID,
	status, summary string,
	by actors.ID,
) error {
	return p.step(ctx, "status")
}

func (p *transactionProbe) Insert(ctx context.Context, args jobs.Args) error {
	return p.step(ctx, "queue")
}

func (p *transactionProbe) Reserve(ctx context.Context, id ID, template SandboxTemplateBinding) error {
	require.Equal(p.t, p.item.ID, id)
	require.Equal(p.t, SandboxTemplateBinding{ID: uuid.UUID{1}, Name: "test-template"}, template)
	return p.step(ctx, "reserve sandbox")
}

func (p *transactionProbe) RequestCleanup(ctx context.Context, id ID) error {
	require.Equal(p.t, p.item.ID, id)
	return p.step(ctx, "cleanup")
}

func assertTransactionFailureCalls(t *testing.T, attempted, calls []string) {
	t.Helper()
	wantCalls := append([]string{}, attempted...)
	if len(attempted) > 1 {
		wantCalls = append(wantCalls, "rollback")
	}
	require.Equal(t, wantCalls, calls)
}

func TestCreateWorkItemStopsBeforeAllocationOnReservationFailure(t *testing.T) {
	t.Parallel()
	stages := []string{"begin", "catalogue", "actor", "create", "assign", "reserve sandbox", "commit"}
	for i, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			_, store, cfg := newItemService(t)
			repo := cfg["demo"]
			repo.SandboxTemplate = SandboxTemplateBinding{ID: uuid.UUID{1}, Name: "test-template"}
			cfg["demo"] = repo
			p := &transactionProbe{itemStore: store, t: t, failAt: stage, cause: errors.New("reservation failed"), selections: cfg}
			s := NewService(Dependencies{Configuration: p, Transactions: p, Actors: p, Repository: p, Sandboxes: p, Client: store})
			ctx := actors.WithActor(t.Context(), actors.Actor{ID: "user", Name: "Alex", Issuer: "test"})
			id, err := s.CreateWorkItem(ctx, CreateRequest{
				RequestID: "request",
				Creation:  Creation{Title: "Review", Description: "Review change", Repository: "demo"},
			})
			require.ErrorIs(t, err, p.cause)
			require.Empty(t, id)
			require.Empty(t, store.allocations)
			assertTransactionFailureCalls(t, stages[:i+1], p.calls)
		})
	}
}

func TestClosureDoesNotCommitParticipantFailures(t *testing.T) {
	t.Parallel()
	for _, operation := range []string{"completion", "cancellation"} {
		t.Run(operation, func(t *testing.T) {
			stages := []string{"begin", "read", "actor", "status"}
			if operation == "cancellation" {
				stages = append(stages, "queue")
			}
			stages = append(stages, "cleanup", "commit")
			for i, stage := range stages {
				t.Run(stage, func(t *testing.T) {
					store := &itemStore{item: WorkItem{
						ID: "item", Status: StatusOpen, Foreman: Session{ExpertID: "lead", SessionID: "session"},
					}}
					p := &transactionProbe{itemStore: store, t: t, failAt: stage, cause: errors.New("closure failed")}
					s := NewService(Dependencies{Transactions: p, Actors: p, Repository: p, Queue: p, Sandboxes: p})
					ctx := actors.WithActor(t.Context(), actors.Actor{
						ID: "agent", Name: "lead", Agent: &actors.AgentSession{Name: "lead", SessionID: "session"},
					})
					var err error
					if operation == "completion" {
						err = s.CompleteWorkItem(ctx, "item", CompleteRequest{Summary: "Done"})
					} else {
						err = s.CancelWorkItem(actors.WithActor(ctx, actors.Actor{ID: "user", Name: "Reviewer"}), "item", "")
					}
					require.ErrorIs(t, err, p.cause)
					assertTransactionFailureCalls(t, stages[:i+1], p.calls)
				})
			}
		})
	}
}

// expertStore exposes binding writes without involving a provider or transaction manager.
type expertStore struct {
	Repository
	t                    *testing.T
	target               Session
	lookupErr, updateErr error
	writes               []Session
}

func (r *expertStore) GetExpert(_ context.Context, id ID, expert string) (Session, error) {
	require.Equal(r.t, ID("item"), id)
	require.Equal(r.t, "spec", expert)
	return r.target, r.lookupErr
}

func (r *expertStore) UpdateSession(_ context.Context, id ID, bound Session) error {
	require.Equal(r.t, ID("item"), id)
	r.writes = append(r.writes, bound)
	if r.updateErr != nil {
		return r.updateErr
	}
	r.target = bound
	return nil
}

func TestBindExpertPreservesAssignment(t *testing.T) {
	t.Parallel()
	failed := errors.New("persistence failed")
	for _, tc := range []struct {
		name, existing, requested     string
		lookupErr, updateErr, wantErr error
		write                         bool
	}{
		{name: "first binding", requested: "session"},
		{name: "same conversation retry", existing: "session", requested: "session"},
		{name: "reassignment", existing: "original", requested: "other", wantErr: apperr.ErrInvalid},
		{name: "invalid provider session", requested: "bad/path", wantErr: apperr.ErrUnavailable},
		{name: "empty provider session", requested: "", wantErr: apperr.ErrUnavailable},
		{name: "unknown expert", requested: "session", lookupErr: apperr.ErrNotFound, wantErr: apperr.ErrNotFound},
		{name: "binding write failure", requested: "session", updateErr: failed, wantErr: failed, write: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &expertStore{
				t:         t,
				target:    Session{ExpertID: "spec", SessionID: tc.existing, AgentID: agents.ID{2}},
				lookupErr: tc.lookupErr, updateErr: tc.updateErr,
			}
			s := NewService(Dependencies{Repository: r})
			if tc.existing != "" {
				r.target.PreparedRevision = "rev"
			}
			allocation := Allocation{SessionID: tc.requested, AgentID: agents.ID{2}, PreparedRevision: "rev"}
			err := s.BindExpert(t.Context(), "item", allocation, "spec")
			expected := Session{ExpertID: "spec", SessionID: tc.requested, AgentID: allocation.AgentID, PreparedRevision: "rev"}
			require.ErrorIs(t, err, tc.wantErr)
			if tc.wantErr == nil {
				require.Equal(t, expected, r.target)
			} else if tc.write {
				require.Equal(t, []Session{expected}, r.writes)
			} else {
				require.Empty(t, r.writes)
			}
		})
	}
}

func TestCreateWorkItemRejectsInvalidInputBeforeDependencies(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		actor     *actors.Actor
		requestID RequestID
		title     string
	}{
		{name: "missing actor", requestID: "request", title: "Review"},
		{name: "blank actor ID", actor: &actors.Actor{ID: " \t", Name: "Alex"}, requestID: "request", title: "Review"},
		{name: "blank actor name", actor: &actors.Actor{ID: "user", Name: " \n"}, requestID: "request", title: "Review"},
		{name: "invalid retry ID", actor: &actors.Actor{ID: "user", Name: "Alex"}, requestID: "bad/path", title: "Review"},
		{name: "missing retry ID", actor: &actors.Actor{ID: "user", Name: "Alex"}, title: "Review"},
		{name: "blank title", actor: &actors.Actor{ID: "user", Name: "Alex"}, requestID: "request", title: " "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			if tc.actor != nil {
				ctx = actors.WithActor(ctx, *tc.actor)
			}
			s := NewService(Dependencies{})
			id, err := s.CreateWorkItem(ctx, CreateRequest{
				RequestID: tc.requestID,
				Creation:  Creation{Title: tc.title, Description: "Review change", Repository: "demo"},
			})
			require.ErrorIs(t, err, apperr.ErrInvalid)
			require.Empty(t, id)
		})
	}
}

func TestCompleteWorkItemRejectsInvalidSummaryBeforeDependencies(t *testing.T) {
	t.Parallel()
	s := NewService(Dependencies{})
	require.ErrorIs(t, s.CompleteWorkItem(t.Context(), "item", CompleteRequest{Summary: " \n"}), apperr.ErrInvalid)
}

func TestCreateWorkItemRetryRejectsChangedFields(t *testing.T) {
	t.Parallel()
	for _, field := range []string{"title", "description", "repository"} {
		t.Run(field, func(t *testing.T) {
			s, store, cfg := newItemService(t)
			// Both repositories resolve, so the conflict must use the saved reservation.
			cfg["other"] = cfg["demo"]
			ctx := actors.WithActor(t.Context(), actors.Actor{ID: "user", Name: "Alex", Issuer: "test"})
			req := CreateRequest{
				RequestID: "request",
				Creation:  Creation{Title: "Review", Description: "Review change", Repository: "demo"},
			}
			id, err := s.CreateWorkItem(ctx, req)
			require.NoError(t, err)
			switch field {
			case "title":
				req.Title = "Different"
			case "description":
				req.Description = "Different"
			case "repository":
				req.Repository = "other"
			}
			retryID, err := s.CreateWorkItem(ctx, req)
			require.ErrorIs(t, err, ErrCreationConflict)
			require.Empty(t, retryID)
			require.Equal(t, id, store.item.ID)
			require.Equal(t, []string{"foreman/" + string(id)}, store.allocations)
		})
	}
}

func TestWorkspaceClosureKeepsFirstOutcomeAndText(t *testing.T) {
	t.Parallel()
	for _, scenario := range []struct {
		name, summary, saved string
		cancel, invalid      bool
	}{
		{name: "completion with text", summary: "  Reviewed.\n", saved: "  Reviewed.\n"},
		{name: "blank completion", summary: " \t\n"},
		{name: "completion text above byte limit", summary: strings.Repeat("é", 8193), invalid: true},
		{name: "cancellation with text", cancel: true, summary: "  Plans changed.\n", saved: "  Plans changed.\n"},
		{name: "blank cancellation", cancel: true, summary: " \t\n"},
		{name: "cancellation text above byte limit", cancel: true, summary: strings.Repeat("é", 8193), invalid: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			service, store, _ := newItemService(t)
			store.item = WorkItem{ID: "item", Status: "open"}
			caller := actors.WithActor(t.Context(), actors.Actor{ID: "other-user", Name: "Reviewer"})
			retryCaller := actors.WithActor(t.Context(), actors.Actor{ID: "another-user", Name: "Another reviewer"})
			closeItem, closeOther := service.CompleteFromWorkspace, service.CancelWorkItem
			wantStatus := "completed"
			var wantJobs []jobs.Args
			if scenario.cancel {
				closeItem, closeOther = closeOther, closeItem
				wantStatus = "canceled"
				wantJobs = []jobs.Args{jobs.CancelConversations{ItemID: "item"}}
			}
			if scenario.invalid {
				require.ErrorIs(t, closeItem(caller, "item", scenario.summary), apperr.ErrInvalid)
				require.Equal(t, "open", store.item.Status)
				require.Empty(t, store.cleanups)
				require.Empty(t, store.queued)
				return
			}
			require.NoError(t, closeItem(caller, "item", scenario.summary))
			require.NoError(t, closeItem(retryCaller, "item", scenario.summary))
			require.NoError(t, closeItem(retryCaller, "item", ""))
			require.ErrorIs(t, closeItem(retryCaller, "item", "Different text"), apperr.ErrConflict)
			require.ErrorIs(t, closeOther(retryCaller, "item", ""), apperr.ErrConflict)
			require.Equal(t, wantStatus, store.item.Status)
			require.Equal(t, scenario.saved, store.item.Summary)
			require.Equal(t, 1, store.closures)
			require.Equal(t, []ID{"item"}, store.cleanups)
			require.ElementsMatch(t, wantJobs, store.queued)
		})
	}
}
