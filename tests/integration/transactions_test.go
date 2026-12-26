//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/agents"
	agentdb "github.com/ember-workbench/briquettes/internal/agents/postgres"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/config"
	"github.com/ember-workbench/briquettes/internal/delegations"
	"github.com/ember-workbench/briquettes/internal/jobs"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/repositories"
	"github.com/ember-workbench/briquettes/internal/workitems"
	"github.com/ember-workbench/briquettes/pkg/pgxtx"
	"github.com/ember-workbench/briquettes/tests/fixtures/postgrestest"
)

// Leave workers stopped so each assertion sees exactly the committed writes.
func queuedApp(t *testing.T, pool *pgxpool.Pool) *testApp {
	t.Helper()
	remote, err := kagent.NewConnections(agentGateway(t, &toolAgent{}))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, remote.Close()) })
	cfg := testConfig()
	repo := cfg.Repositories["demo"]
	repo.Sandbox = "demo"
	cfg.Repositories["demo"] = repo
	app, _ := newService(t, pool, cfg, testAdapters(remote))
	return app
}

func TestDispatchBelongsToOneWorkItem(t *testing.T) {
	ctx := t.Context()
	pool := poolWithRoster(t, testConfig())
	app := queuedApp(t, pool)
	first := createTestWorkItem(t, ctx, app, "First", "Owns the delegation")
	second := createTestWorkItem(t, ctx, app, "Second", "Has the same team")
	owner := actors.WithActor(ctx, testAgent(first.Foreman.SessionID, "foreman"))
	other := actors.WithActor(ctx, testAgent(second.Foreman.SessionID, "foreman"))
	req := delegations.MessageRequest{ExpertID: "spec", Message: "Work"}
	sent, err := app.Experts.SendExpertMessage(owner, workitems.ID(first.ID), req)
	require.NoError(t, err)
	req.DelegationID = sent
	_, err = app.Experts.SendExpertMessage(other, workitems.ID(second.ID), req)
	require.ErrorIs(t, err, apperr.ErrInvalid)
	require.NoError(t, app.Experts.Dispatch(ctx, jobs.Dispatch{ItemID: second.ID, ExpertID: req.ExpertID, DelegationID: string(sent), MessageID: string(sent), Message: req.Message}))
	require.NoError(t, app.Experts.HandleExpertResponseEvent(ctx, workitems.ID(second.ID), delegations.ExpertResponseEvent{DelegationID: sent, Payload: []byte(`{}`)}))
	var sending bool
	var events int
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT sending, (SELECT count(*) FROM delegation_response_events)
		FROM delegation_dispatches WHERE message_id = @message`, pgx.StrictNamedArgs{"message": sent}).Scan(&sending, &events))
	require.False(t, sending)
	require.Zero(t, events)
}

func TestQueueFailureRollsBackAdmissionAndClosure(t *testing.T) {
	ctx := t.Context()
	pool := poolWithRoster(t, testConfig())
	app := queuedApp(t, pool)
	item := createTestWorkItem(t, ctx, app, "Atomic writes", "Exercise queue failure")
	owner := actors.WithActor(ctx, testAgent(item.Foreman.SessionID, "foreman"))
	user := actors.WithActor(ctx, actors.Actor{ID: "creator", Name: "fixture"})
	_, err := pool.Exec(ctx, "ALTER TABLE river_job ADD CONSTRAINT reject_jobs CHECK (false) NOT VALID")
	require.NoError(t, err)
	_, err = app.Experts.SendExpertMessage(owner, workitems.ID(item.ID), delegations.MessageRequest{ExpertID: "spec", Message: "Work"})
	require.ErrorIs(t, err, apperr.ErrUnavailable)
	_, err = app.Sandboxes.RequestSandbox(owner, workitems.ID(item.ID))
	require.ErrorIs(t, err, apperr.ErrUnavailable)
	require.ErrorIs(t, app.CancelWorkItem(user, workitems.ID(item.ID), ""), apperr.ErrUnavailable)
	var writes int
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM delegations) +
		       (SELECT count(*) FROM delegation_dispatches) +
		       (SELECT count(*) FROM work_item_sandboxes WHERE status IS NOT NULL)`).Scan(&writes))
	require.Zero(t, writes)
	current, err := app.GetWorkItem(user, workitems.ID(item.ID))
	require.NoError(t, err)
	require.Equal(t, "open", current.Status)
	_, err = pool.Exec(ctx, "ALTER TABLE river_job DROP CONSTRAINT reject_jobs")
	require.NoError(t, err)
	require.NoError(t, app.CancelWorkItem(user, workitems.ID(item.ID), ""))
	require.NoError(t, app.CancelWorkItem(user, workitems.ID(item.ID), ""))
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM river_job WHERE kind = 'cancel_conversations'").Scan(&writes))
	require.Equal(t, 1, writes)
}

func TestCreationRollsBackWhenSandboxReservationFails(t *testing.T) {
	pool := poolWithRoster(t, testConfig())
	app := queuedApp(t, pool)
	ctx := actors.WithActor(t.Context(), actors.Actor{ID: "creator", Name: "fixture"})
	req := workitems.CreateRequest{
		RequestID:  "retry-creation",
		Repository: "demo", Title: "Atomic creation", Description: "Reserve a sandbox",
	}
	_, err := pool.Exec(ctx, "ALTER TABLE work_item_sandboxes ADD CONSTRAINT reject_reservation CHECK (false)")
	require.NoError(t, err)
	_, err = app.createAndRead(ctx, req)
	require.ErrorIs(t, err, apperr.ErrUnavailable)
	var writes int
	require.NoError(t, pool.QueryRow(ctx, `
   SELECT (SELECT count(*) FROM actors) +
          (SELECT count(*) FROM work_items) +
          (SELECT count(*) FROM work_item_experts) +
          (SELECT count(*) FROM work_item_sandboxes)`).Scan(&writes))
	require.Zero(t, writes)
	_, err = pool.Exec(ctx, "ALTER TABLE work_item_sandboxes DROP CONSTRAINT reject_reservation")
	require.NoError(t, err)
	item, err := app.createAndRead(ctx, req)
	require.NoError(t, err)
	require.NotEmpty(t, item.Foreman.SessionID)
	require.NoError(t, pool.QueryRow(ctx, `
   SELECT count(*) FROM work_item_sandboxes WHERE work_item_id = @item`,
		pgx.StrictNamedArgs{"item": item.ID}).Scan(&writes))
	require.Equal(t, 1, writes)
}

func TestTransactionContextAcrossRepositories(t *testing.T) {
	ctx := t.Context()
	pool := poolWithRoster(t, testConfig())
	app := queuedApp(t, pool)
	item := createTestWorkItem(t, ctx, app, "Atomic change", "Check transaction visibility")
	const delegationID = "new-delegation"
	require.Error(t, app.Delegations.CreateDelegation(ctx, workitems.ID(item.ID), delegationID, "spec"))
	require.Error(t, app.Queue.Insert(ctx, jobs.NotifyForeman{WorkItemID: item.ID}))
	other := postgrestest.Pool(t)
	txCtx, open, err := app.Transactions.BeginWorkItem(ctx, workitems.ID(item.ID))
	require.NoError(t, err)
	defer app.Transactions.Rollback(txCtx)
	require.True(t, open)
	_, err = app.Transactions.Begin(txCtx)
	require.Error(t, err)
	_, err = pgxtx.Connection(txCtx, other)
	require.Error(t, err)
	_, err = pgxtx.RequireTx(txCtx, other)
	require.Error(t, err)
	child, cancel := context.WithCancel(txCtx)
	defer cancel()
	require.NoError(t, app.Delegations.CreateDelegation(child, workitems.ID(item.ID), delegationID, "spec"))
	require.NoError(t, app.Queue.Insert(child, jobs.NotifyForeman{WorkItemID: item.ID}))
	inside, err := app.GetWorkItem(child, workitems.ID(item.ID))
	require.NoError(t, err)
	require.Len(t, inside.Experts["spec"].Delegations, 1)
	outside, err := app.GetWorkItem(ctx, workitems.ID(item.ID))
	require.NoError(t, err)
	require.Empty(t, outside.Experts["spec"].Delegations)
	app.Transactions.Rollback(txCtx)
	require.Error(t, app.Transactions.Commit(txCtx))
	after, err := app.GetWorkItem(ctx, workitems.ID(item.ID))
	require.NoError(t, err)
	require.Empty(t, after.Experts["spec"].Delegations)
	var count int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM river_job WHERE kind = 'notify_foreman'").Scan(&count))
	require.Zero(t, count)
}

func TestCanceledTransactionDoesNotCommit(t *testing.T) {
	pool := poolWithRoster(t, testConfig())
	app := queuedApp(t, pool)
	item := createTestWorkItem(t, t.Context(), app, "Cancel", "Roll back dispatch")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	txCtx, _, err := app.Transactions.BeginWorkItem(ctx, workitems.ID(item.ID))
	require.NoError(t, err)
	defer app.Transactions.Rollback(txCtx)
	require.NoError(t, app.Delegations.CreateDelegation(txCtx, workitems.ID(item.ID), "interrupted", "spec"))
	cancel()
	err = app.Transactions.Commit(txCtx)
	app.Transactions.Rollback(txCtx)
	require.ErrorIs(t, err, context.Canceled)
	retained, err := app.GetWorkItem(t.Context(), workitems.ID(item.ID))
	require.NoError(t, err)
	require.Empty(t, retained.Experts["spec"].Delegations)
}

func TestClosureRollsBackWhenSandboxDeletionCannotBeQueued(t *testing.T) {
	ctx := t.Context()
	pool := poolWithRoster(t, testConfig())
	app := queuedApp(t, pool)
	item := createTestWorkItem(t, ctx, app, "Atomic cleanup", "Keep the sandbox if closure fails")
	id := workitems.ID(item.ID)
	owner := actors.WithActor(ctx, testAgent(item.Foreman.SessionID, "foreman"))
	_, err := app.Sandboxes.RequestSandbox(owner, id)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, "ALTER TABLE river_job ADD CONSTRAINT reject_cleanup CHECK (kind <> 'delete_sandbox')")
	require.NoError(t, err)
	user := actors.WithActor(ctx, actors.Actor{ID: "user", Name: "User"})
	require.ErrorIs(t, app.CancelWorkItem(user, id, ""), apperr.ErrUnavailable)
	current, err := app.GetWorkItem(ctx, id)
	require.NoError(t, err)
	require.Equal(t, "open", current.Status)
	require.NotNil(t, current.Sandbox)
	require.Equal(t, "preparing", current.Sandbox.Status)
	var count int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM river_job WHERE kind='cancel_conversations'").Scan(&count))
	require.Zero(t, count)
	_, err = pool.Exec(ctx, "ALTER TABLE river_job DROP CONSTRAINT reject_cleanup")
	require.NoError(t, err)
	require.NoError(t, app.CancelWorkItem(user, id, ""))
	current, err = app.GetWorkItem(ctx, id)
	require.NoError(t, err)
	require.Equal(t, "canceled", current.Status)
	require.Equal(t, "deleting", current.Sandbox.Status)
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM river_job WHERE kind='delete_sandbox'").Scan(&count))
	require.Equal(t, 1, count)
}

func expertResponseEvent(t *testing.T, id delegations.ID, provider, session, state string) delegations.ExpertResponseEvent {
	t.Helper()
	payload, err := json.Marshal(map[string]any{"statusUpdate": map[string]any{"taskId": provider, "contextId": session, "status": map[string]string{"state": state}}})
	require.NoError(t, err)
	return delegations.ExpertResponseEvent{DelegationID: id, Payload: payload}
}

func TestExpertResponseEventSurvivesRestartAndQueueFailures(t *testing.T) {
	ctx := t.Context()
	pool := poolWithRoster(t, testConfig())
	app := queuedApp(t, pool)
	item := createTestWorkItem(t, ctx, app, "Expert responses", "Process saved callbacks")
	owner := actors.WithActor(ctx, testAgent(item.Foreman.SessionID, "foreman"))
	itemID := workitems.ID(item.ID)
	id, err := app.Experts.SendExpertMessage(owner, itemID, delegations.MessageRequest{ExpertID: "spec", Message: "Work"})
	require.NoError(t, err)
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, sql, args...)
		require.NoError(t, err)
	}
	tx, _, err := app.Transactions.BeginWorkItem(ctx, itemID)
	require.NoError(t, err)
	defer app.Transactions.Rollback(tx)
	require.NoError(t, app.BindExpert(tx, itemID, workitems.Allocation{AgentID: agents.ID(fixtureAgentID("spec")), SessionID: "session", PreparedRevision: "revision"}, "spec"))
	require.NoError(t, app.Transactions.Commit(tx))
	event := expertResponseEvent(t, id, "provider", "session", "TASK_STATE_COMPLETED")
	exec("ALTER TABLE river_job ADD CONSTRAINT reject_processing CHECK (kind <> 'process_expert_response_event')")
	require.ErrorIs(t, app.Experts.HandleExpertResponseEvent(ctx, itemID, event), apperr.ErrUnavailable)
	var count int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM delegation_response_events").Scan(&count))
	require.Zero(t, count)
	exec("ALTER TABLE river_job DROP CONSTRAINT reject_processing")
	for range 2 {
		require.NoError(t, app.Experts.HandleExpertResponseEvent(ctx, itemID, event))
	}
	var job jobs.ProcessExpertResponseEvent
	var payload, args []byte
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT e.id::text, e.payload, j.args, count(*) OVER ()
		FROM delegation_response_events e CROSS JOIN river_job j
		WHERE j.kind = 'process_expert_response_event'`).Scan(&job.EventID, &payload, &args, &count))
	require.Equal(t, 1, count)
	require.JSONEq(t, string(event.Payload), string(payload))
	require.JSONEq(t, `{"EventID":"`+job.EventID+`"}`, string(args))
	worker := queuedApp(t, pool).Experts
	require.ErrorIs(t, worker.ProcessExpertResponseEvent(ctx, job), jobs.RetryAfter(jobs.RetryInterval))
	exec("UPDATE delegations SET provider_task_id='provider' WHERE id=@id", pgx.StrictNamedArgs{"id": id})
	exec("ALTER TABLE river_job ADD CONSTRAINT reject_notification CHECK (kind <> 'notify_foreman')")
	require.ErrorIs(t, worker.ProcessExpertResponseEvent(ctx, job), apperr.ErrUnavailable)
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(processed_at) FROM delegation_response_events").Scan(&count))
	require.Zero(t, count)
	exec("ALTER TABLE river_job DROP CONSTRAINT reject_notification")
	for range 2 {
		require.NoError(t, worker.ProcessExpertResponseEvent(ctx, job))
	}
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT count(*) FROM delegation_response_events e JOIN river_job j ON j.args->>'EventID' = e.id::text
		WHERE e.processed_at IS NOT NULL AND j.kind = 'notify_foreman'`).Scan(&count))
	require.Equal(t, 1, count)
}

func TestReservationFreezesAgentIDs(t *testing.T) {
	pool := postgrestest.Pool(t)
	provider := &toolAgent{sessionUIDs: map[string]uuid.UUID{}}
	remote, err := kagent.NewConnections(agentGateway(t, provider))
	require.NoError(t, err)
	defer remote.Close()
	cfg := testConfig()
	repo := cfg.Repositories["demo"]
	repo.Sandbox = "demo"
	cfg.Repositories["demo"] = repo
	seedRoster(t, pool, cfg)
	app, _ := newService(t, pool, cfg, testAdapters(remote))
	actor := actors.Actor{ID: "creator", Name: "fixture"}
	ctx := actors.WithActor(t.Context(), actor)
	req := workitems.CreateRequest{RequestID: "first", Repository: "demo", Title: "Review", Description: "Check this change"}
	catalogue := agents.NewService(config.DefaultNamespace, agentdb.NewRepository(pool), app.Transactions)
	replace := func(name string) agents.ID {
		t.Helper()
		id := agents.ID(uuid.New())
		provider.mu.Lock()
		provider.sessionUIDs[name] = uuid.UUID(id)
		provider.mu.Unlock()
		require.NoError(t, catalogue.ApplyAgent(ctx, name, &agents.Agent{ID: id, HarnessName: "runtime", Conditions: []agents.Condition{{Type: "Ready", Status: "False"}}}))
		return id
	}
	lead, spec := replace("foreman"), replace("spec")
	app, _ = newService(t, pool, cfg, testAdapters(remote))
	first, err := app.CreateWorkItem(ctx, req)
	require.NoError(t, err)
	check := func(id workitems.ID, foreman, expert agents.ID) {
		t.Helper()
		tx, _, err := app.Transactions.BeginWorkItem(ctx, id)
		require.NoError(t, err)
		defer app.Transactions.Rollback(tx)
		saved, err := app.Repository.GetReservation(tx, id)
		require.NoError(t, err)
		require.Equal(t, foreman, saved.Foreman.AgentID)
		require.Equal(t, "pinned-foreman", saved.Foreman.PreparedRevision)
		member, err := app.Repository.GetExpert(tx, id, "spec")
		require.NoError(t, err)
		require.Equal(t, expert, member.AgentID)
	}
	require.NoError(t, app.StartForeman(ctx, string(first), false))
	check(first, lead, spec)
	require.NoError(t, catalogue.ApplyAgent(ctx, "foreman", nil))
	require.NoError(t, catalogue.ApplyAgent(ctx, "spec", nil))
	recovered, err := app.CreateWorkItem(ctx, req)
	require.NoError(t, err)
	require.Equal(t, first, recovered)
	req.RequestID = "second"
	_, err = app.CreateWorkItem(ctx, req)
	require.ErrorIs(t, err, apperr.ErrInvalid)
	newLead, newSpec := replace("foreman"), replace("spec")
	_, err = app.CreateWorkItem(ctx, req)
	require.ErrorIs(t, err, apperr.ErrInvalid)
	app, _ = newService(t, pool, cfg, testAdapters(remote))
	second, err := app.CreateWorkItem(ctx, req)
	require.NoError(t, err)
	require.NoError(t, app.StartForeman(ctx, string(second), false))
	check(second, newLead, newSpec)
	check(first, lead, spec)
	delete(cfg.Repositories, "demo")
	req.RequestID = "first"
	recovered, err = app.CreateWorkItem(ctx, req)
	require.NoError(t, err)
	require.Equal(t, first, recovered)
}

func TestRejectReplacementSessions(t *testing.T) {
	for _, name := range []string{"foreman", "spec"} {
		t.Run(name, func(t *testing.T) {
			pool := poolWithRoster(t, testConfig())
			provider := &toolAgent{sessionUIDs: map[string]uuid.UUID{name: uuid.New()}}
			remote, err := kagent.NewConnections(agentGateway(t, provider))
			require.NoError(t, err)
			defer remote.Close()
			app, _ := newService(t, pool, testConfig(), testAdapters(remote))
			actor := actors.Actor{ID: "creator", Name: "fixture"}
			ctx := actors.WithActor(t.Context(), actor)
			req := workitems.CreateRequest{RequestID: "mismatch", Repository: "demo", Title: "Review", Description: "Check the assignment"}
			id, err := app.CreateWorkItem(ctx, req)
			require.NoError(t, err)
			require.NoError(t, app.StartForeman(ctx, string(id), false))
			if name == "foreman" {
				saved, err := app.Repository.GetByRequest(ctx, actor.Issuer, actor.ID, req.RequestID)
				require.NoError(t, err)
				require.Empty(t, saved.Foreman.SessionID)
				require.Empty(t, saved.Foreman.PreparedRevision)
				require.Equal(t, agents.ID(fixtureAgentID(name)), saved.Foreman.AgentID)
				return
			}
			require.NoError(t, err)
			saved, err := app.Repository.GetByRequest(ctx, actor.Issuer, actor.ID, req.RequestID)
			require.NoError(t, err)
			dispatch := queueSpecDispatch(t, app, id, saved.Foreman.SessionID, "Review")
			require.NoError(t, app.Experts.Dispatch(ctx, dispatch))
			require.NoError(t, app.Experts.Dispatch(ctx, dispatch))
			_, err = app.Delegations.GetDispatch(ctx, dispatch)
			require.ErrorIs(t, err, apperr.ErrNotFound)
			result, err := app.Delegations.GetDelegation(ctx, id, delegations.ID(dispatch.DelegationID))
			require.NoError(t, err)
			require.Equal(t, delegations.StatusFailed, result.Status)
			require.Empty(t, result.SessionID)
			provider.mu.Lock()
			defer provider.mu.Unlock()
			require.Empty(t, provider.requests)
		})
	}
}

func TestSessionAndMarkerCommitTogether(t *testing.T) {
	ctx := t.Context()
	pool := poolWithRoster(t, testConfig())
	app := queuedApp(t, pool)
	item := createTestWorkItem(t, ctx, app, "Atomic send", "Verify first dispatch")
	id := workitems.ID(item.ID)
	dispatch := queueSpecDispatch(t, app, id, item.Foreman.SessionID, "Review")
	_, err := pool.Exec(ctx, `
ALTER TABLE delegation_dispatches
ADD CONSTRAINT reject_send CHECK (NOT sending)`)
	require.NoError(t, err)
	require.ErrorIs(t, app.Experts.Dispatch(ctx, dispatch), apperr.ErrUnavailable)
	pending, err := app.Delegations.GetDispatch(ctx, dispatch)
	require.NoError(t, err)
	require.False(t, pending.Sending)
	require.Empty(t, pending.Session)
	_, err = pool.Exec(ctx, "ALTER TABLE delegation_dispatches DROP CONSTRAINT reject_send")
	require.NoError(t, err)
	require.NoError(t, app.Experts.Dispatch(ctx, dispatch))
	require.NoError(t, app.Experts.Dispatch(ctx, dispatch))
	tx, _, err := app.Transactions.BeginWorkItem(ctx, id)
	require.NoError(t, err)
	defer app.Transactions.Rollback(tx)
	member, err := app.Repository.GetExpert(tx, id, "spec")
	require.NoError(t, err)
	require.Equal(t, uuid.NewSHA1(uuid.NameSpaceURL, []byte(item.ID+"/spec")).String(), member.SessionID)
	require.Equal(t, "pinned-spec", member.PreparedRevision)
}

func queueSpecDispatch(t *testing.T, app *testApp, id workitems.ID, foremanSession, message string) jobs.Dispatch {
	t.Helper()
	owner := actors.WithActor(t.Context(), testAgent(foremanSession, "foreman"))
	delegationID, err := app.Experts.SendExpertMessage(owner, id, delegations.MessageRequest{ExpertID: "spec", Message: message})
	require.NoError(t, err)
	return jobs.Dispatch{
		ItemID:       string(id),
		ExpertID:     "spec",
		DelegationID: string(delegationID),
		MessageID:    string(delegationID),
		Message:      message,
	}
}

func TestReservationFreezesSandboxTemplate(t *testing.T) {
	pool := postgrestest.Pool(t)
	provider := &toolAgent{sessionUIDs: map[string]uuid.UUID{}}
	remote, err := kagent.NewConnections(agentGateway(t, provider))
	require.NoError(t, err)
	defer remote.Close()
	cfg := testConfig()
	seedRoster(t, pool, cfg)
	app, _ := newService(t, pool, cfg, testAdapters(remote))
	ctx := actors.WithActor(t.Context(), actors.Actor{ID: "creator", Name: "fixture"})
	repo, err := app.Config.Get(ctx, "demo")
	require.NoError(t, err)
	firstTemplate := *repo.SandboxTemplateID
	require.NoError(t, app.Config.Assign(ctx, "demo", repositories.Assignment{TeamID: repo.TeamID}, repo.AssignmentVersion))
	req := workitems.CreateRequest{RequestID: "first", Repository: "demo", Title: "Review", Description: "Check this change"}
	_, err = app.CreateWorkItem(ctx, req)
	require.ErrorContains(t, err, "Assign a sandbox template")
	require.NoError(t, app.Config.Assign(ctx, "demo", repositories.Assignment{TeamID: repo.TeamID, SandboxTemplateID: &firstTemplate}, repo.AssignmentVersion+1))
	first, err := app.CreateWorkItem(ctx, req)
	require.NoError(t, err)
	catalogue := agents.NewService(config.DefaultNamespace, agentdb.NewRepository(pool), app.Transactions)
	replacement := uuid.New()
	require.NoError(t, catalogue.ApplySandboxTemplate(ctx, "alternate", &agents.SandboxTemplate{ID: replacement, Readiness: agents.Pending}))
	require.NoError(t, app.Config.Assign(ctx, "demo", repositories.Assignment{TeamID: repo.TeamID, SandboxTemplateID: &replacement}, repo.AssignmentVersion+2))
	req.RequestID = "second"
	second, err := app.CreateWorkItem(ctx, req)
	require.NoError(t, err)
	original, err := app.GetWorkItem(ctx, first)
	require.NoError(t, err)
	require.Equal(t, firstTemplate.String(), original.SandboxTemplate.ID)
	changed, err := app.GetWorkItem(ctx, second)
	require.NoError(t, err)
	require.Equal(t, replacement.String(), changed.SandboxTemplate.ID)
	require.Equal(t, "alternate", changed.SandboxTemplate.Name)
}
