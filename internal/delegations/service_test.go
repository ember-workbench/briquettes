package delegations

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/jobs"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

type dispatchScope struct {
	open    bool
	active  context.Context
	commits int
	cancel  context.CancelFunc
}

func (s *dispatchScope) BeginWorkItem(ctx context.Context, _ workitems.ID) (context.Context, bool, error) {
	if s.active != nil {
		return nil, false, errors.New("nested transaction")
	}
	s.active, s.cancel = context.WithCancel(ctx)
	return s.active, s.open, nil
}
func (s *dispatchScope) Commit(ctx context.Context) error {
	if ctx != s.active {
		return errors.New("wrong transaction")
	}
	s.commits++
	return nil
}
func (s *dispatchScope) Rollback(context.Context) { s.cancel(); s.active = nil }

type dispatchStore struct {
	Repository
	Assignments
	scope   *dispatchScope
	calls   []string
	failure error
}

func (s *dispatchStore) record(ctx context.Context, step string) error {
	if ctx != s.scope.active {
		return errors.New("operation outside dispatch transaction")
	}
	s.calls = append(s.calls, step)
	return nil
}

func (s *dispatchStore) AuthorizeForeman(ctx context.Context, _ workitems.ID) error {
	return s.record(ctx, "authorize")
}
func (s *dispatchStore) CreateDelegation(ctx context.Context, _ workitems.ID, _ ID, _ string) error {
	return s.record(ctx, "task")
}
func (s *dispatchStore) CreateDispatch(ctx context.Context, _ workitems.ID, _ ID, _, _ string) error {
	return s.record(ctx, "dispatch")
}
func (s *dispatchStore) Insert(ctx context.Context, _ jobs.Args) error {
	if err := s.record(ctx, "enqueue"); err != nil {
		return err
	}
	return s.failure
}

func TestSendExpertMessageUsesOneScope(t *testing.T) {
	scope := &dispatchScope{}
	store := &dispatchStore{scope: scope, failure: errors.New("queue down")}
	service := NewService(Dependencies{Transactions: scope, Teams: store, Repository: store, Queue: store})
	request := MessageRequest{ExpertID: "spec", Message: "Investigate"}
	_, err := service.SendExpertMessage(t.Context(), "work", request)
	require.ErrorIs(t, err, apperr.ErrInvalid)
	require.Empty(t, store.calls)
	scope.open = true
	result, err := service.SendExpertMessage(t.Context(), "work", request)
	require.ErrorIs(t, err, store.failure)
	require.Empty(t, result)
	require.Nil(t, scope.active)
	require.Zero(t, scope.commits)
	require.ElementsMatch(t, []string{"authorize", "task", "dispatch", "enqueue"}, store.calls)
	store.failure = nil
	_, err = service.SendExpertMessage(t.Context(), "work", request)
	require.NoError(t, err)
	require.Equal(t, 1, scope.commits)
	require.Nil(t, scope.active)
}

type dispatchProbe struct {
	*dispatchStore
	Client
	task        Delegation
	pending     PendingDispatch
	queued      []jobs.Args
	sent        []SendRequest
	sendErr     error
	sendResults []error
	markers     []bool
	removed     bool
	event       StoredExpertResponseEvent
}

func (p *dispatchProbe) service() *Service {
	return NewService(Dependencies{Transactions: p.scope, Repository: p, Teams: p, Binder: p, Client: p, Queue: p, Locks: p})
}

func (p *dispatchProbe) TryLock(context.Context, string, string) (func(), error) {
	return func() {}, nil
}
func (p *dispatchProbe) GetDelegation(context.Context, workitems.ID, ID) (Delegation, error) {
	return p.task, nil
}
func (p *dispatchProbe) GetDispatch(context.Context, jobs.Dispatch) (PendingDispatch, error) {
	return p.pending, nil
}
func (p *dispatchProbe) BindExpert(context.Context, workitems.ID, workitems.Allocation, string) error {
	return nil
}
func (p *dispatchProbe) UpdateDispatchSending(_ context.Context, _ workitems.ID, _ ID, _ string, sending bool) error {
	p.markers = append(p.markers, sending)
	p.pending.Sending = sending
	return nil
}
func (p *dispatchProbe) DeleteDispatch(context.Context, workitems.ID, ID, string) (bool, error) {
	p.removed = true
	return true, nil
}
func (p *dispatchProbe) UpdateDelegationStatus(_ context.Context, _ workitems.ID, _ ID, task Delegation) error {
	p.task = task
	return nil
}
func (p *dispatchProbe) RecordExpertResponseEvent(_ context.Context, id workitems.ID, event ExpertResponseEvent) (EventID, error) {
	if p.event.WorkItemID != "" {
		return "", nil
	}
	p.event = StoredExpertResponseEvent{WorkItemID: id, ExpertResponseEvent: event}
	return "event", nil
}
func (p *dispatchProbe) GetExpertResponseEvent(context.Context, EventID) (StoredExpertResponseEvent, error) {
	return p.event, nil
}
func (p *dispatchProbe) MarkExpertResponseEventProcessed(context.Context, EventID) (bool, error) {
	return true, nil
}
func (p *dispatchProbe) Insert(_ context.Context, job jobs.Args) error {
	p.queued = append(p.queued, job)
	return nil
}
func (p *dispatchProbe) Send(_ context.Context, r SendRequest) (TaskRef, error) {
	p.sent = append(p.sent, r)
	err := p.sendErr
	if len(p.sendResults) > 0 {
		err, p.sendResults = p.sendResults[0], p.sendResults[1:]
	}
	return TaskRef{SessionID: r.SessionID, TaskID: "provider"}, err
}

var errTestBusy = errors.New("provider busy")
var errTestRejected = errors.New("provider rejected send")

func (p *dispatchProbe) DispatchBusy(err error) bool     { return errors.Is(err, errTestBusy) }
func (p *dispatchProbe) DispatchRejected(err error) bool { return errors.Is(err, errTestRejected) }

func newDispatchProbe() *dispatchProbe {
	return &dispatchProbe{dispatchStore: &dispatchStore{scope: &dispatchScope{open: true}}, pending: PendingDispatch{Next: true, Open: true, Session: "session"}}
}

func TestContinuationRequiresAcknowledgedTaskForSameExpert(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		task     Delegation
		accepted bool
	}{
		{"different expert", Delegation{ExpertID: "other", ProviderID: "provider"}, false},
		{"awaiting acknowledgement", Delegation{ExpertID: "spec"}, false},
		{"acknowledged", Delegation{ExpertID: "spec", ProviderID: "provider"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newDispatchProbe()
			p.task = tc.task
			result, err := p.service().SendExpertMessage(t.Context(), "item", MessageRequest{DelegationID: "task", ExpertID: "spec", Message: "More"})
			if !tc.accepted {
				require.ErrorIs(t, err, apperr.ErrInvalid)
				require.Empty(t, p.queued)
				return
			}
			require.NoError(t, err)
			require.Equal(t, "task", string(result))
			require.Len(t, p.queued, 1)
			d := p.queued[0].(jobs.Dispatch)
			require.NotEmpty(t, d.MessageID)
			require.NotEqual(t, d.DelegationID, d.MessageID)
			p.pending.ProviderID = tc.task.ProviderID
			require.NoError(t, p.service().Dispatch(t.Context(), d))
			require.Len(t, p.sent, 1)
			require.Equal(t, "provider", p.sent[0].TaskID)
			require.Equal(t, "task", p.sent[0].DelegationID)
		})
	}
}

func TestDispatchRecovery(t *testing.T) {
	t.Parallel()
	d := jobs.Dispatch{ItemID: "item", ExpertID: "spec", DelegationID: "task", MessageID: "task", Message: "Review"}
	t.Run("waits for earlier message", func(t *testing.T) {
		p := newDispatchProbe()
		p.pending.Next = false
		require.ErrorIs(t, p.service().Dispatch(t.Context(), d), jobs.RetryAfter(time.Second))
		require.Empty(t, p.sent)
		require.False(t, p.removed)
	})
	t.Run("closure before send", func(t *testing.T) {
		p := newDispatchProbe()
		p.scope.open = false
		require.NoError(t, p.service().Dispatch(t.Context(), d))
		require.Empty(t, p.sent)
		require.Empty(t, p.queued)
		require.Equal(t, "canceled", p.task.Status)
	})
	for _, tc := range []struct {
		name           string
		alreadySending bool
		wantCalls      int
	}{
		{"lost acknowledgement", false, 1}, {"restarted during send", true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newDispatchProbe()
			p.pending.Sending = tc.alreadySending
			p.sendErr = context.DeadlineExceeded
			require.NoError(t, p.service().Dispatch(t.Context(), d))
			require.Len(t, p.sent, tc.wantCalls)
			require.True(t, p.removed)
			require.Equal(t, "dispatch_unconfirmed", p.task.Status)
			require.Equal(t, []jobs.Args{jobs.NotifyForeman{WorkItemID: "item", ExpertID: "spec", DelegationID: "task", EventID: "task", Status: "dispatch_unconfirmed"}}, p.queued)
		})
	}
}

func TestDispatchProviderOutcomes(t *testing.T) {
	d := jobs.Dispatch{ItemID: "item", ExpertID: "spec", DelegationID: "task", MessageID: "task"}
	for _, tc := range []struct {
		name    string
		results []error
		markers []bool
		status  string
		notices int
	}{
		{"busy then accepted", []error{errTestBusy, nil}, []bool{true, false, true}, "pending", 0},
		{"busy until exhausted", []error{errTestBusy, errTestBusy, errTestBusy}, []bool{true, false, true, false, true}, "failed", 1},
		{"explicit rejection", []error{errTestRejected}, []bool{true}, "failed", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := newDispatchProbe()
				p.sendResults = tc.results
				require.NoError(t, p.service().Dispatch(t.Context(), d))
				require.Len(t, p.sent, len(tc.results))
				require.Equal(t, tc.markers, p.markers)
				require.Equal(t, tc.status, p.task.Status)
				require.Len(t, p.queued, tc.notices)
				require.True(t, p.removed)
			})
		})
	}
}

func TestDispatchCanceledDuringBusyBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := newDispatchProbe()
		p.sendErr = errTestBusy
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() {
			done <- p.service().Dispatch(ctx, jobs.Dispatch{ItemID: "item", ExpertID: "spec", DelegationID: "task", MessageID: "task"})
		}()
		synctest.Wait()
		cancel()
		require.ErrorIs(t, <-done, context.Canceled)
		require.Equal(t, []bool{true, false}, p.markers)
		require.Len(t, p.sent, 1)
		require.False(t, p.removed)
		require.Empty(t, p.queued)
	})
}

func TestEarlyResponseWaitsForMatchingAcknowledgement(t *testing.T) {
	t.Parallel()
	p := newDispatchProbe()
	p.task = Delegation{Status: "pending", ExpertID: "spec", SessionID: "session"}
	s := p.service()
	event := ExpertResponseEvent{DelegationID: "task", Payload: []byte(`{"state":"ready"}`)}
	ref := TaskRef{TaskID: "provider", SessionID: "session"}
	s.deps.DecodeResponseWebhook = func(body []byte) (TaskRef, bool, error) {
		require.Equal(t, string(event.Payload), string(body))
		return ref, true, nil
	}
	for range 2 {
		require.NoError(t, s.HandleExpertResponseEvent(t.Context(), "item", event))
	}
	job := jobs.ProcessExpertResponseEvent{EventID: "event"}
	require.Equal(t, []jobs.Args{job}, p.queued)
	require.ErrorIs(t, s.ProcessExpertResponseEvent(t.Context(), job), jobs.RetryAfter(time.Second))
	p.task.ProviderID = "provider"
	require.NoError(t, s.ProcessExpertResponseEvent(t.Context(), job))
	require.Len(t, p.queued, 2)
	id, body, err := s.BuildForemanNotification(t.Context(), p.queued[1].(jobs.NotifyForeman))
	require.NoError(t, err)
	require.Equal(t, "task/response-notice/event", id)
	require.Contains(t, body, "spec")
}

func TestStaleExpertResponseSettlesWithoutNotification(t *testing.T) {
	for _, tc := range []struct {
		name string
		open bool
		ref  TaskRef
	}{
		{"closed work item", false, TaskRef{TaskID: "provider", SessionID: "session"}},
		{"different task", true, TaskRef{TaskID: "other", SessionID: "session"}},
		{"different session", true, TaskRef{TaskID: "provider", SessionID: "other"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newDispatchProbe()
			p.scope.open = tc.open
			p.task = Delegation{ProviderID: "provider", SessionID: "session"}
			p.event = StoredExpertResponseEvent{WorkItemID: "item", ExpertResponseEvent: ExpertResponseEvent{DelegationID: "task"}}
			s := p.service()
			s.deps.DecodeResponseWebhook = func([]byte) (TaskRef, bool, error) { return tc.ref, true, nil }
			require.NoError(t, s.ProcessExpertResponseEvent(t.Context(), jobs.ProcessExpertResponseEvent{EventID: "event"}))
			require.Equal(t, 1, p.scope.commits)
			require.Empty(t, p.queued)
		})
	}
}
