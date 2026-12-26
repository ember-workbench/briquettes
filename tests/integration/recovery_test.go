//go:build integration

package integration

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/conversations"
	"github.com/ember-workbench/briquettes/internal/delegations"
	jobdb "github.com/ember-workbench/briquettes/internal/jobs/postgres"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/sandboxes"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

func TestConcurrentCreationAcrossReplicas(t *testing.T) {
	pool := poolWithRoster(t, testConfig())
	remote, err := kagent.NewConnections(agentGateway(t, &toolAgent{}))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, remote.Close()) })
	first := startService(t, pool, testConfig(), remote)
	other := startService(t, pool, testConfig(), remote)
	ctx := actors.WithActor(t.Context(), actors.Actor{Issuer: "jobs", ID: "timer", Name: "scheduler"})
	request := workitems.CreateRequest{RequestID: "same", Title: "Create once", Description: "Concurrent submission", Repository: "demo"}
	var group sync.WaitGroup
	var items [2]workitems.Detail
	var errs [2]error
	for i, replica := range []*testApp{first, other} {
		group.Go(func() { items[i], errs[i] = replica.createAndRead(ctx, request) })
	}
	group.Wait()
	require.NoError(t, errs[0])
	require.NoError(t, errs[1])
	require.Equal(t, items[0], items[1])
	boundID, err := other.ConversationWorkItemID(ctx, items[0].Foreman.SessionID)
	require.NoError(t, err)
	item, err := other.GetWorkItem(ctx, boundID)
	require.NoError(t, err)
	require.Equal(t, items[0], item)
	listed, err := other.FindWorkItems(ctx)
	require.NoError(t, err)
	require.Equal(t, []workitems.Detail{item}, listed)
	request.Title = "Conflict"
	_, err = first.createAndRead(ctx, request)
	require.ErrorIs(t, err, workitems.ErrCreationConflict)
	_, err = first.ListExperts(actors.WithActor(ctx, testAgent(item.Foreman.SessionID, "spec")), workitems.ID(item.ID))
	require.ErrorIs(t, err, apperr.ErrInvalid)
	otherIssuer := actors.WithActor(ctx, actors.Actor{Issuer: "another", ID: "timer", Name: "scheduler"})
	separate, err := other.createAndRead(otherIssuer, request)
	require.NoError(t, err)
	require.NotEqual(t, item.ID, separate.ID)
}

type deliveryProbe struct {
	delegations.Client
	conversations.DeliveryClient
	sent     chan delegations.SendRequest
	release  chan struct{}
	notices  chan conversations.ForemanNotification
	attempts atomic.Int32
}

func (p *deliveryProbe) Send(ctx context.Context, r delegations.SendRequest) (delegations.TaskRef, error) {
	p.attempts.Add(1)
	select {
	case p.sent <- r:
	case <-ctx.Done():
		return delegations.TaskRef{}, ctx.Err()
	}
	select {
	case <-p.release:
		return delegations.TaskRef{SessionID: r.SessionID, TaskID: "accepted"}, nil
	case <-ctx.Done():
		return delegations.TaskRef{}, ctx.Err()
	}
}
func (p *deliveryProbe) SendForemanNotification(ctx context.Context, n conversations.ForemanNotification) error {
	select {
	case p.notices <- n:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestDispatchRecovery(t *testing.T) {
	for _, tc := range []struct {
		name      string
		loseReply bool
	}{{"early duplicate and distinct callbacks", false}, {"accepted send with lost database write", true}} {
		t.Run(tc.name, func(t *testing.T) {
			pool := poolWithRoster(t, testConfig())
			remote, err := kagent.NewConnections(agentGateway(t, &toolAgent{}))
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, remote.Close()) })
			clients := testAdapters(remote)
			probe := &deliveryProbe{Client: clients.messaging, DeliveryClient: clients.notices, sent: make(chan delegations.SendRequest, 2), release: make(chan struct{}), notices: make(chan conversations.ForemanNotification, 4)}
			clients.messaging, clients.notices = probe, probe
			service, _ := newService(t, pool, testConfig(), clients)
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			item := createTestWorkItem(t, ctx, service, "Dispatch", "Recover queued work")
			ctx = actors.WithActor(ctx, testAgent(item.Foreman.SessionID, "foreman"))
			task, err := service.Experts.SendExpertMessage(ctx, workitems.ID(item.ID), delegations.MessageRequest{ExpertID: "spec", Message: "Work"})
			require.NoError(t, err)
			// A new process can start work that committed before any worker was running.
			service, workers := newService(t, pool, testConfig(), clients)
			require.NoError(t, workers.Start(t.Context()))
			defer func() { require.NoError(t, workers.Stop(ctx)) }()
			var send delegations.SendRequest
			select {
			case send = <-probe.sent:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if tc.loseReply {
				// Fail the transaction recording provider acceptance. The already committed
				// send marker must prevent River's retry from calling the provider again.
				_, err = pool.Exec(ctx, "ALTER TABLE delegations ADD CONSTRAINT lose_reply CHECK (provider_task_id IS NULL)")
				require.NoError(t, err)
				close(probe.release)
				require.Eventually(t, func() bool {
					response, err := service.Experts.GetExpertResponse(ctx, workitems.ID(item.ID), delegations.ResponseRequest{DelegationID: task})
					return err == nil && response.Status == "dispatch_unconfirmed"
				}, 10*time.Second, 20*time.Millisecond)
				require.EqualValues(t, 1, probe.attempts.Load())
				return
			}
			for _, event := range []struct{ provider, state string }{
				{"accepted", "TASK_STATE_INPUT_REQUIRED"}, {"accepted", "TASK_STATE_INPUT_REQUIRED"}, {"accepted", "TASK_STATE_COMPLETED"}, {"wrong", "TASK_STATE_COMPLETED"},
			} {
				require.NoError(t, service.Experts.HandleExpertResponseEvent(ctx, workitems.ID(item.ID), expertResponseEvent(t, task, event.provider, send.SessionID, event.state)))
			}
			close(probe.release)
			var ids []string
			for len(ids) < 2 {
				select {
				case n := <-probe.notices:
					ids = append(ids, n.MessageID)
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
			}
			var expected []string
			rows, err := pool.Query(ctx, `SELECT delegation_id || '/response-notice/' || id::text FROM delegation_response_events WHERE payload->'statusUpdate'->>'taskId'='accepted' AND processed_at IS NOT NULL`)
			require.NoError(t, err)
			expected, err = pgx.CollectRows(rows, pgx.RowTo[string])
			require.NoError(t, err)
			require.ElementsMatch(t, expected, ids)
			var count int
			require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM delegation_response_events").Scan(&count))
			require.Equal(t, 3, count)
		})
	}
}

type lateSandbox struct {
	sandboxes.Runtime
	started chan struct{}
	release chan struct{}
	deleted chan string
	clones  atomic.Int32
}

func (b *lateSandbox) Create(ctx context.Context, _ sandboxes.CreateRequest) (sandboxes.RuntimeSandbox, error) {
	close(b.started)
	select {
	case <-b.release:
		return sandboxes.RuntimeSandbox{ID: "late", State: "ready", ExpiresAt: time.Now().Add(time.Hour)}, nil
	case <-ctx.Done():
		return sandboxes.RuntimeSandbox{}, ctx.Err()
	}
}
func (b *lateSandbox) StartProcess(context.Context, string, sandboxes.StartRequest) (sandboxes.Process, error) {
	b.clones.Add(1)
	return sandboxes.Process{}, context.Canceled
}
func (b *lateSandbox) Delete(_ context.Context, id string) error { b.deleted <- id; return nil }

func TestCompletionDuringSandboxCreation(t *testing.T) {
	pool := poolWithRoster(t, testConfig())
	remote, err := kagent.NewConnections(agentGateway(t, &toolAgent{}))
	require.NoError(t, err)
	defer remote.Close()
	box := &lateSandbox{started: make(chan struct{}), release: make(chan struct{}), deleted: make(chan string, 1)}
	cfg := testConfig()
	repo := cfg.Repositories["demo"]
	repo.Sandbox = "demo"
	cfg.Repositories["demo"] = repo
	clients := testAdapters(remote)
	clients.runtime = box
	s, workers := newService(t, pool, cfg, clients)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	require.NoError(t, workers.Start(ctx))
	defer func() { require.NoError(t, workers.Stop(ctx)) }()
	item := createTestWorkItem(t, ctx, s, "Sandbox", "Close during creation")
	ctx = actors.WithActor(ctx, testAgent(item.Foreman.SessionID, "foreman"))
	for range 2 {
		response, err := s.Sandboxes.RequestSandbox(ctx, workitems.ID(item.ID))
		require.NoError(t, err)
		require.Equal(t, "preparing", string(response.Status))
	}
	select {
	case <-box.started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	err = s.CompleteWorkItem(ctx, workitems.ID(item.ID), workitems.CompleteRequest{Summary: "Done"})
	require.NoError(t, err)
	closed, err := s.GetWorkItem(ctx, workitems.ID(item.ID))
	require.NoError(t, err)
	require.Equal(t, "deleting", closed.Sandbox.Status)
	close(box.release)
	select {
	case id := <-box.deleted:
		require.Equal(t, "late", id)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	require.Zero(t, box.clones.Load())
	require.Eventually(t, func() bool {
		w, err := s.GetWorkItem(ctx, workitems.ID(item.ID))
		return err == nil && w.Status == "completed" && w.Sandbox.Status == "deleted" && w.Summary == "Done"
	}, time.Second, 10*time.Millisecond)
}

// lostClone cancels the worker after the clone starts and before its process ID is saved.
type lostClone struct {
	sandboxes.Runtime
	cancel context.CancelFunc
	starts int
}

func (b *lostClone) Create(context.Context, sandboxes.CreateRequest) (sandboxes.RuntimeSandbox, error) {
	return sandboxes.RuntimeSandbox{ID: "box", State: "ready", ExpiresAt: time.Now().Add(time.Hour)}, nil
}

func (b *lostClone) StartProcess(context.Context, string, sandboxes.StartRequest) (sandboxes.Process, error) {
	b.starts++
	b.cancel()
	return sandboxes.Process{}, context.Canceled
}

func TestSandboxRecoveryDoesNotRepeatUnconfirmedClone(t *testing.T) {
	pool := poolWithRoster(t, testConfig())
	remote, err := kagent.NewConnections(agentGateway(t, &toolAgent{}))
	require.NoError(t, err)
	defer remote.Close()
	ctx := t.Context()
	attempt, cancel := context.WithCancel(ctx)
	defer cancel()
	client := &lostClone{cancel: cancel}
	cfg := testConfig()
	repo := cfg.Repositories["demo"]
	repo.Sandbox = "demo"
	cfg.Repositories["demo"] = repo
	clients := testAdapters(remote)
	clients.runtime = client
	service, _ := newService(t, pool, cfg, clients)
	item := createTestWorkItem(t, ctx, service, "Sandbox", "Recover interrupted clone")
	foreman := actors.WithActor(ctx, testAgent(item.Foreman.SessionID, "foreman"))
	_, err = service.Sandboxes.RequestSandbox(foreman, workitems.ID(item.ID))
	require.NoError(t, err)

	// Run each attempt directly so the queue cannot race the simulated restart.
	worker := func() *sandboxes.Worker {
		return sandboxes.NewWorker(sandboxes.WorkerDependencies{Transactions: service.Transactions, Queue: service.Queue, Client: client, Repository: service.SandboxStore, Locks: jobdb.NewLocks(pool), Repositories: service.RepoLookup})
	}
	created := time.Now()
	require.ErrorIs(t, worker().PrepareSandbox(attempt, item.ID, created), context.Canceled)
	require.NoError(t, worker().PrepareSandbox(ctx, item.ID, created))
	require.Equal(t, 1, client.starts)
	recovered, err := service.GetWorkItem(foreman, workitems.ID(item.ID))
	require.NoError(t, err)
	require.Equal(t, "error", recovered.Sandbox.Status)
	require.Contains(t, recovered.Sandbox.Error, "clone start was not confirmed")
	require.NotNil(t, recovered.Sandbox.ExpiresAt)
}

type lostSessionReply struct {
	workitems.Client
	target string
	calls  []string
	lost   workitems.Allocation
}

func (p *lostSessionReply) CreateSession(ctx context.Context, target config.AgentRef, key string) (workitems.Allocation, error) {
	if target.Name != p.target {
		return p.Client.CreateSession(ctx, target, key)
	}
	p.calls = append(p.calls, key)
	allocation, err := p.Client.CreateSession(ctx, target, key)
	if err == nil && len(p.calls) == 1 {
		p.lost = allocation
		return workitems.Allocation{}, context.DeadlineExceeded
	}
	return allocation, err
}

func TestLostForemanSessionReply(t *testing.T) {
	pool := poolWithRoster(t, testConfig())
	remote, err := kagent.NewConnections(agentGateway(t, &toolAgent{}))
	require.NoError(t, err)
	defer remote.Close()
	clients := testAdapters(remote)
	probe := &lostSessionReply{Client: clients.sessions, target: "foreman"}
	clients.sessions = probe
	app, _ := newService(t, pool, testConfig(), clients)
	actor := actors.Actor{ID: "creator", Name: "fixture"}
	ctx := actors.WithActor(t.Context(), actor)
	req := workitems.CreateRequest{RequestID: "retry", Repository: "demo", Title: "Retry", Description: "Recover session"}
	id, err := app.CreateWorkItem(ctx, req)
	require.NoError(t, err)
	require.Error(t, app.StartForeman(ctx, string(id), false))
	first, err := app.Repository.GetByRequest(ctx, actor.Issuer, actor.ID, req.RequestID)
	require.NoError(t, err)
	require.Empty(t, first.Foreman.SessionID)
	require.Empty(t, first.Foreman.PreparedRevision)
	for range 2 {
		id, err := app.CreateWorkItem(ctx, req)
		require.NoError(t, err)
		require.Equal(t, first.ID, id)
	}
	require.NoError(t, app.StartForeman(ctx, string(first.ID), false))
	require.Equal(t, []string{string(first.ID), string(first.ID)}, probe.calls)
	saved, err := app.Repository.GetByRequest(ctx, actor.Issuer, actor.ID, req.RequestID)
	require.NoError(t, err)
	require.NotEmpty(t, saved.Foreman.SessionID)
	require.Equal(t, "pinned-foreman", saved.Foreman.PreparedRevision)
}

func TestLostExpertSessionReply(t *testing.T) {
	ctx := t.Context()
	pool := poolWithRoster(t, testConfig())
	provider := &toolAgent{}
	remote, err := kagent.NewConnections(agentGateway(t, provider))
	require.NoError(t, err)
	defer remote.Close()
	clients := testAdapters(remote)
	probe := &lostSessionReply{Client: clients.sessions, target: "spec"}
	clients.sessions = probe
	app, _ := newService(t, pool, testConfig(), clients)
	item := createTestWorkItem(t, ctx, app, "Lost reply", "Recover expert session")
	id := workitems.ID(item.ID)
	first := queueSpecDispatch(t, app, id, item.Foreman.SessionID, "First")
	require.NoError(t, app.Experts.Dispatch(ctx, first))
	failed, err := app.Delegations.GetDelegation(ctx, id, delegations.ID(first.DelegationID))
	require.NoError(t, err)
	require.Equal(t, delegations.StatusFailed, failed.Status)
	require.Empty(t, failed.SessionID)
	second := queueSpecDispatch(t, app, id, item.Foreman.SessionID, "Second")
	require.NoError(t, app.Experts.Dispatch(ctx, second))
	require.Equal(t, []string{item.ID + "/spec", item.ID + "/spec"}, probe.calls)
	tx, _, err := app.Transactions.BeginWorkItem(ctx, id)
	require.NoError(t, err)
	defer app.Transactions.Rollback(tx)
	saved, err := app.Repository.GetExpert(tx, id, "spec")
	require.NoError(t, err)
	require.NotEmpty(t, probe.lost.SessionID)
	require.Equal(t, probe.lost.SessionID, saved.SessionID)
	require.Equal(t, probe.lost.PreparedRevision, saved.PreparedRevision)
	provider.mu.Lock()
	defer provider.mu.Unlock()
	require.Len(t, provider.requests, 1)
	require.Equal(t, second.MessageID, provider.requests[0].Message.ID)
}
