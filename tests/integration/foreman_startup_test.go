//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/actors"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/internal/kagent"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

func TestForemanStartupReservationRollsBackAndDoesNotBackfill(t *testing.T) {
	pool := poolWithRoster(t, testConfig())
	app := queuedApp(t, pool)
	ctx := actors.WithActor(t.Context(), actors.Actor{ID: "creator", Name: "User"})
	request := workitems.CreateRequest{
		RequestID: "startup", Repository: "demo", Title: "Review", Description: "Review the change.",
	}
	_, err := pool.Exec(ctx, `ALTER TABLE river_job ADD CONSTRAINT reject_startup CHECK (kind <> 'start_foreman')`)
	require.NoError(t, err)
	_, err = app.CreateWorkItem(ctx, request)
	require.ErrorIs(t, err, apperr.ErrUnavailable)
	var count int
	require.NoError(t, pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM work_items) + (SELECT count(*) FROM river_job)`).Scan(&count))
	require.Zero(t, count)
	_, err = pool.Exec(ctx, `ALTER TABLE river_job DROP CONSTRAINT reject_startup`)
	require.NoError(t, err)
	id, err := app.CreateWorkItem(ctx, request)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `DELETE FROM river_job WHERE kind = 'start_foreman'`)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE work_items SET status='open', status_reason=NULL WHERE id=@item`, pgx.StrictNamedArgs{"item": id})
	require.NoError(t, err)
	legacy, err := app.CreateWorkItem(ctx, request)
	require.NoError(t, err)
	require.Equal(t, id, legacy)
	request.Description = "Different."
	_, err = app.CreateWorkItem(ctx, request)
	require.ErrorIs(t, err, workitems.ErrCreationConflict)
	_, err = app.CreateWorkItem(t.Context(), request)
	require.ErrorIs(t, err, apperr.ErrInvalid)
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = 'start_foreman'`).Scan(&count))
	require.Zero(t, count)
}

type rejectedOpening struct{}

func (rejectedOpening) SendOpening(context.Context, workitems.OpeningMessage) error {
	return apperr.ErrInvalid
}

func TestForemanStartupFailureSurvivesQueueRetention(t *testing.T) {
	pool := poolWithRoster(t, testConfig())
	remote, err := kagent.NewConnections(agentGateway(t, &toolAgent{}))
	require.NoError(t, err)
	defer remote.Close()
	clients := testAdapters(remote)
	clients.opening = rejectedOpening{}
	app, _ := newService(t, pool, testConfig(), clients)
	ctx := actors.WithActor(t.Context(), actors.Actor{ID: "creator", Name: "User"})
	id, err := app.CreateWorkItem(ctx, workitems.CreateRequest{
		RequestID: "startup", Repository: "demo", Title: "Review", Description: "Review the change.",
	})
	require.NoError(t, err)
	require.NoError(t, app.StartForeman(ctx, string(id), false))
	_, err = pool.Exec(ctx, `DELETE FROM river_job WHERE kind = 'start_foreman'`)
	require.NoError(t, err)
	detail, err := app.GetWorkItem(ctx, id)
	require.NoError(t, err)
	require.Equal(t, "failed", detail.Status)
	require.NotNil(t, detail.StatusReason)
	require.Equal(t, "foreman_startup_failed", string(*detail.StatusReason))
	require.Empty(t, detail.Summary)
	require.NoError(t, app.CancelWorkItem(ctx, id, "Canceled by user"))
	require.NoError(t, app.StartForeman(ctx, string(id), false))
	detail, err = app.GetWorkItem(ctx, id)
	require.NoError(t, err)
	require.Equal(t, "canceled", detail.Status)
	require.Nil(t, detail.StatusReason)
	require.Equal(t, "Canceled by user", detail.Summary)
}
