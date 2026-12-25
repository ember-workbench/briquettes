//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/actors"
	actordb "github.com/ember-workbench/briquettes/internal/actors/postgres"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/auth/github"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

func TestActorLifecycleAcrossLoginsAndRetries(t *testing.T) {
	pool := poolWithRoster(t, testConfig())
	ctx := t.Context()
	actorStore := actordb.NewActorRepository(pool)
	original := github.Session{UserID: 42, Login: "original"}
	renamed := github.Session{UserID: 42, Login: "renamed"}
	require.NoError(t, actorStore.RecordLogin(ctx, original.Actor()))
	require.NoError(t, actorStore.RecordLogin(ctx, renamed.Actor()))
	remote, err := kagent.NewConnections(agentGateway(t, &toolAgent{}))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, remote.Close()) })
	app := startService(t, pool, testConfig(), remote)
	stale := actors.WithActor(ctx, original.Actor())
	r := workitems.CreateRequest{RequestID: "one", Creation: workitems.Creation{Title: "Ticket", Description: "Details", Repository: "demo"}}
	item, err := app.createAndRead(stale, r)
	require.NoError(t, err)
	retry, err := app.createAndRead(actors.WithActor(ctx, renamed.Actor()), r)
	require.NoError(t, err)
	require.Equal(t, item.ID, retry.ID)
	var count int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM actors").Scan(&count))
	require.Equal(t, 1, count, "assigning a team creates no actors")

	other := actors.WithActor(ctx, actors.Actor{Issuer: "automation", ID: "42", Name: "scheduler"})
	require.NoError(t, app.CancelWorkItem(other, workitems.ID(item.ID), ""))
	require.NoError(t, app.CancelWorkItem(stale, workitems.ID(item.ID), ""))
	var login, issuer string
	var created, canceled time.Time
	require.NoError(t, pool.QueryRow(ctx, `SELECT creator.display_name,canceler.issuer,w.created_at,w.closed_at
 FROM work_items w JOIN actors creator ON creator.id=w.created_by JOIN actors canceler ON canceler.id=w.closed_by
 WHERE w.id=@item AND w.status='canceled'`, pgx.StrictNamedArgs{"item": item.ID}).Scan(&login, &issuer, &created, &canceled))
	require.Equal(t, "renamed", login)
	require.Equal(t, "automation", issuer)
	require.False(t, canceled.Before(created))

	r.RequestID = "two"
	second, err := app.createAndRead(stale, r)
	require.NoError(t, err)
	owner := actors.WithActor(ctx, testAgent(second.Foreman.SessionID, "foreman"))
	complete := workitems.CompleteRequest{Summary: "Done"}
	var first time.Time
	for i := range 2 {
		err = app.CompleteWorkItem(owner, workitems.ID(second.ID), complete)
		require.NoError(t, err)
		var completed time.Time
		var actor string
		require.NoError(t, pool.QueryRow(ctx, `SELECT a.external_id,w.closed_at FROM work_items w
 JOIN actors a ON a.id=w.closed_by WHERE w.id=@item AND w.status='completed'`, pgx.StrictNamedArgs{"item": second.ID}).Scan(&actor, &completed))
		require.Equal(t, "foreman-actor", actor)
		if i == 0 {
			first = completed
		}
		require.Equal(t, first, completed)
	}
}

func TestWorkspaceClosureRaceRetainsTheFirstActorAndText(t *testing.T) {
	cfg := testConfig()
	pool := poolWithRoster(t, cfg)
	remote, err := kagent.NewConnections(agentGateway(t, &toolAgent{}))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, remote.Close()) })
	app := startService(t, pool, cfg, remote)
	ctx := t.Context()
	item := createTestWorkItem(t, ctx, app, "Review closure", "Verify the result")
	id := workitems.ID(item.ID)

	type outcome struct {
		status, login, summary string
		close                  func(context.Context, workitems.ID, string) error
		err                    error
	}
	attempts := []outcome{
		{status: "completed", login: "reviewer", summary: "  Verified.  ", close: app.CompleteFromWorkspace},
		{status: "canceled", login: "operator", summary: "  Plans changed.  ", close: app.CancelWorkItem},
	}
	started := make(chan struct{})
	results := make(chan outcome, len(attempts))
	for index, attempt := range attempts {
		go func() {
			<-started
			caller := github.Session{UserID: int64(index + 100), Login: attempt.login}.Actor()
			attempt.err = attempt.close(actors.WithActor(ctx, caller), id, attempt.summary)
			results <- attempt
		}()
	}
	close(started)
	winner, loser := <-results, <-results
	if winner.err != nil {
		winner, loser = loser, winner
	}
	require.NoError(t, winner.err)
	require.ErrorIs(t, loser.err, apperr.ErrConflict)

	var status, summary, closer string
	var closedAt time.Time
	read := func() {
		require.NoError(t, pool.QueryRow(ctx, `SELECT w.status,w.summary,a.display_name,w.closed_at
 FROM work_items w JOIN actors a ON a.id=w.closed_by WHERE w.id=@item`, pgx.StrictNamedArgs{"item": id}).Scan(&status, &summary, &closer, &closedAt))
	}
	read()
	require.Equal(t, winner.status, status)
	require.Equal(t, winner.summary, summary)
	require.Equal(t, winner.login, closer)
	require.False(t, closedAt.IsZero())
	firstClosure := closedAt
	retry := actors.WithActor(ctx, github.Session{UserID: 200, Login: "retry"}.Actor())
	require.NoError(t, winner.close(retry, id, ""))
	read()
	require.Equal(t, winner.summary, summary)
	require.Equal(t, winner.login, closer)
	require.Equal(t, firstClosure, closedAt)
}
