//go:build integration

package integration

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/agents"
	agentdb "github.com/ember-workbench/briquettes/internal/agents/postgres"
	"github.com/ember-workbench/briquettes/internal/postgres"
)

func TestCatalogueReconciliation(t *testing.T) {
	ctx := t.Context()
	pool := testPool(t)
	db := agentdb.NewRepository(pool)
	s := agents.NewService("team", db, postgres.NewTransactions(pool))
	a := agents.Agent{ID: agents.ID(uuid.New()), HarnessName: "runtime", Conditions: []agents.Condition{{Type: "Ready", Status: "False"}, {Type: "Accepted", Status: "True"}}, DesiredRevision: "next", LatestSuccessfulRevision: "previous"}
	h := agents.Harness{ID: uuid.New(), Runtime: "codex"}
	check := func(link *uuid.UUID, archived bool) string {
		t.Helper()
		var id *uuid.UUID
		var gone bool
		var count int
		var version string
		require.NoError(t, pool.QueryRow(ctx, `
 SELECT
     harness_id,
     archived_at IS NOT NULL,
     jsonb_array_length(conditions),
     xmin::text
 FROM agents
 WHERE id = @id
 `, pgx.StrictNamedArgs{"id": uuid.UUID(a.ID)}).Scan(&id, &gone, &count, &version))
		require.Equal(t, link, id)
		require.Equal(t, archived, gone)
		require.Equal(t, 2, count)
		return version
	}
	require.NoError(t, s.ApplyAgent(ctx, "review", &a))
	check(nil, false)
	require.NoError(t, s.ApplyHarness(ctx, "runtime", &h))
	version := check(&h.ID, false)
	require.NoError(t, s.ApplyAgent(ctx, "review", &a))
	require.NoError(t, s.ApplyHarness(ctx, "runtime", &h))
	require.Equal(t, version, check(&h.ID, false))
	require.NoError(t, s.ApplyHarness(ctx, "runtime", nil))
	check(nil, false)
	h.ID = uuid.New()
	require.NoError(t, s.ApplyHarness(ctx, "runtime", &h))
	check(&h.ID, false)
	keys, err := db.Active(ctx, "team")
	require.NoError(t, err)
	require.ElementsMatch(t, []agents.Key{{Kind: agents.AgentKind, Name: "review"}, {Kind: agents.HarnessKind, Name: "runtime"}}, keys)
	other, err := db.Active(ctx, "other")
	require.NoError(t, err)
	require.Empty(t, other)
	b := a
	b.ID = agents.ID(uuid.New())
	_, err = pool.Exec(ctx, `
 ALTER TABLE agents
 ADD CONSTRAINT reject_replacement
 CHECK (name <> 'review' OR archived_at IS NOT NULL) NOT VALID`)
	require.NoError(t, err)
	require.Error(t, s.ApplyAgent(ctx, "review", &b))
	check(&h.ID, false)
	_, err = pool.Exec(ctx, "ALTER TABLE agents DROP CONSTRAINT reject_replacement")
	require.NoError(t, err)
	require.NoError(t, s.ApplyAgent(ctx, "review", &b))
	check(&h.ID, true)
	require.NoError(t, s.ApplyHarness(ctx, "runtime", nil))
	check(&h.ID, true)
	require.NoError(t, s.ApplyHarness(ctx, "runtime", &h))
	require.NoError(t, s.ApplyAgent(ctx, "review", nil))
	require.NoError(t, s.ApplyAgent(ctx, "review", &a))
	check(&h.ID, false)
}
