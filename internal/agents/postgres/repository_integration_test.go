//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/agents"
	agentdb "github.com/ember-workbench/briquettes/internal/agents/postgres"
	"github.com/ember-workbench/briquettes/pkg/pgxtx"
	"github.com/ember-workbench/briquettes/tests/fixtures/postgrestest"
)

func TestMain(m *testing.M) { postgrestest.Run(m) }

func writeCatalogue(ctx context.Context, pool *pgxpool.Pool, write func(context.Context) error) error {
	txs := pgxtx.NewManager(pool)
	tx, err := txs.Begin(ctx)
	if err != nil {
		return err
	}
	defer txs.Rollback(tx)
	if err := write(tx); err != nil {
		return err
	}
	return txs.Commit(tx)
}

// resourceWriter applies one named resource per transaction, as a repository caller would.
func resourceWriter[T any](ctx context.Context, pool *pgxpool.Pool, namespace string, save func(context.Context, string, string, *T) error) func(string, *T) error {
	return func(name string, value *T) error {
		return writeCatalogue(ctx, pool, func(tx context.Context) error { return save(tx, namespace, name, value) })
	}
}

func TestCatalogueReconciliation(t *testing.T) {
	ctx := t.Context()
	pool := postgrestest.Pool(t)
	repo := agentdb.NewRepository(pool)
	saveAgent := resourceWriter(ctx, pool, "team", repo.SaveAgent)
	saveHarness := resourceWriter(ctx, pool, "team", repo.SaveHarness)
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
	require.NoError(t, saveAgent("review", &a))
	check(nil, false)
	require.NoError(t, saveHarness("runtime", &h))
	version := check(&h.ID, false)
	require.NoError(t, saveAgent("review", &a))
	require.NoError(t, saveHarness("runtime", &h))
	require.Equal(t, version, check(&h.ID, false))
	require.NoError(t, saveHarness("runtime", nil))
	check(nil, false)
	h.ID = uuid.New()
	require.NoError(t, saveHarness("runtime", &h))
	check(&h.ID, false)
	keys, err := agentdb.NewQueries(pool).Active(ctx, "team")
	require.NoError(t, err)
	require.ElementsMatch(t, []agents.Key{{Kind: agents.AgentKind, Name: "review"}, {Kind: agents.HarnessKind, Name: "runtime"}}, keys)
	other, err := agentdb.NewQueries(pool).Active(ctx, "other")
	require.NoError(t, err)
	require.Empty(t, other)
	b := a
	b.ID = agents.ID(uuid.New())
	_, err = pool.Exec(ctx, `
 ALTER TABLE agents
 ADD CONSTRAINT reject_replacement
 CHECK (name <> 'review' OR archived_at IS NOT NULL) NOT VALID`)
	require.NoError(t, err)
	require.Error(t, saveAgent("review", &b))
	check(&h.ID, false)
	_, err = pool.Exec(ctx, "ALTER TABLE agents DROP CONSTRAINT reject_replacement")
	require.NoError(t, err)
	require.NoError(t, saveAgent("review", &b))
	check(&h.ID, true)
	require.NoError(t, saveHarness("runtime", nil))
	check(&h.ID, true)
	require.NoError(t, saveHarness("runtime", &h))
	require.NoError(t, saveAgent("review", nil))
	require.NoError(t, saveAgent("review", &a))
	check(&h.ID, false)
}

func TestSharedTemplate(t *testing.T) {
	ctx := t.Context()
	pool := postgrestest.Pool(t)
	repo := agentdb.NewRepository(pool)
	saveAgent := resourceWriter(ctx, pool, "team", repo.SaveAgent)
	saveTemplate := resourceWriter(ctx, pool, "team", repo.SaveTemplate)
	a := agents.Agent{ID: agents.ID(uuid.New()), HarnessName: "runtime", TemplateName: "shared"}
	require.NoError(t, saveAgent("one", &a))
	b := a
	b.ID = agents.ID(uuid.New())
	require.NoError(t, saveAgent("two", &b))
	check := func(name string, ref *string, id *uuid.UUID) {
		t.Helper()
		var actual *uuid.UUID
		var declared *string
		require.NoError(t, pool.QueryRow(ctx, `
SELECT
    agent_template_name,
    agent_template_id
FROM agents
WHERE namespace = 'team'
  AND name = @name
`, pgx.StrictNamedArgs{"name": name}).Scan(&declared, &actual))
		require.Equal(t, ref, declared)
		require.Equal(t, id, actual)
	}
	check("one", &a.TemplateName, nil)
	template := agents.AgentTemplate{ID: uuid.New(), Description: "Review", Skills: []string{"go"}}
	require.NoError(t, saveTemplate("shared", &template))
	check("one", &a.TemplateName, &template.ID)
	check("two", &b.TemplateName, &template.ID)
	require.NoError(t, saveAgent("one", nil))
	b.TemplateName = ""
	require.NoError(t, saveAgent("two", &b))
	require.NoError(t, saveTemplate("shared", nil))
	check("one", &a.TemplateName, &template.ID)
	check("two", nil, nil)
	require.NoError(t, saveAgent("one", &a))
	check("one", &a.TemplateName, nil)
	template.ID = uuid.New()
	require.NoError(t, saveTemplate("shared", &template))
	check("one", &a.TemplateName, &template.ID)
	keys, err := agentdb.NewQueries(pool).Active(ctx, "team")
	require.NoError(t, err)
	require.Contains(t, keys, agents.Key{Kind: "AgentTemplate", Name: "shared"})
}

func TestModelReferences(t *testing.T) {
	ctx := t.Context()
	pool := postgrestest.Pool(t)
	repo := agentdb.NewRepository(pool)
	saveTemplate := resourceWriter(ctx, pool, "team", repo.SaveTemplate)
	saveHarness := resourceWriter(ctx, pool, "team", repo.SaveHarness)
	saveOtherModel := resourceWriter(ctx, pool, "other", repo.SaveModel)
	saveModel := resourceWriter(ctx, pool, "team", repo.SaveModel)
	ref := agents.ModelReference{Namespace: "team", Name: "shared"}
	template := agents.AgentTemplate{ID: uuid.New(), Model: &ref}
	h := agents.Harness{ID: uuid.New(), Runtime: "kagent", Models: map[agents.ModelPurpose]agents.ModelReference{
		"memory":     ref,
		"summarizer": ref,
	}}
	require.NoError(t, saveTemplate("review", &template))
	require.NoError(t, saveHarness("runtime", &h))
	check := func(templateID, modelID *uuid.UUID, purposes int) {
		t.Helper()
		var link *uuid.UUID
		require.NoError(t, pool.QueryRow(ctx, `
SELECT model_config_id
FROM agent_templates
WHERE id = @id
`, pgx.StrictNamedArgs{"id": template.ID}).Scan(&link))
		require.Equal(t, templateID, link)
		var count int
		require.NoError(t, pool.QueryRow(ctx, `
SELECT count(*)
FROM harness_models
WHERE harness_id = @harness
  AND model_config_id IS NOT DISTINCT FROM @model::uuid
`, pgx.StrictNamedArgs{"harness": h.ID, "model": modelID}).Scan(&count))
		require.Equal(t, purposes, count)
	}
	check(nil, nil, 2)
	model := agents.ModelConfig{ID: uuid.New(), Model: "fast", Provider: "Ollama"}

	require.NoError(t, saveOtherModel("shared", &model))
	check(nil, nil, 2)
	model.ID = uuid.New()
	require.NoError(t, saveModel("shared", &model))
	check(&model.ID, &model.ID, 2)
	keys, err := agentdb.NewQueries(pool).Active(ctx, "team")
	require.NoError(t, err)
	require.Contains(t, keys, agents.Key{Kind: "ModelConfig", Name: "shared"})
	replacement := model
	replacement.ID = uuid.New()
	replacement.Model = ""
	_, err = pool.Exec(ctx, `
ALTER TABLE harness_models
ADD CONSTRAINT reject_link
CHECK (model_config_id IS NULL) NOT VALID`)
	require.NoError(t, err)
	require.Error(t, saveModel("shared", &replacement))
	check(&model.ID, &model.ID, 2)
	_, err = pool.Exec(ctx, "ALTER TABLE harness_models DROP CONSTRAINT reject_link")
	require.NoError(t, err)
	require.NoError(t, saveModel("shared", &replacement))
	check(&replacement.ID, &replacement.ID, 2)
	ref.Namespace = "other"
	require.NoError(t, saveTemplate("review", &template))
	check(nil, &replacement.ID, 2)
	delete(h.Models, "memory")
	require.NoError(t, saveHarness("runtime", &h))
	require.NoError(t, saveModel("shared", &replacement))
	check(nil, &replacement.ID, 1)
	require.NoError(t, saveModel("shared", nil))
	check(nil, nil, 1)
	ref.Namespace = "team"
	ref.ExternalKind = "Other.example.org"
	require.NoError(t, saveTemplate("review", &template))
	require.NoError(t, saveModel("shared", &model))
	check(nil, &model.ID, 1)
}

func TestExplicitEgressGrants(t *testing.T) {
	ctx := t.Context()
	pool := postgrestest.Pool(t)
	repo := agentdb.NewRepository(pool)
	saveAgent := resourceWriter(ctx, pool, "team", repo.SaveAgent)
	savePolicy := resourceWriter(ctx, pool, "team", repo.SavePolicy)
	a := agents.Agent{ID: agents.ID(uuid.New()), HarnessName: "runtime", EgressPolicies: []agents.PolicyReference{{Name: "git"}, {Name: "other", ExternalKind: "Other.example.org"}}}
	b := a
	b.ID = agents.ID(uuid.New())
	require.NoError(t, saveAgent("one", &a))
	require.NoError(t, saveAgent("two", &b))
	check := func(owner agents.ID, want map[string]*uuid.UUID) {
		t.Helper()
		rows, err := pool.Query(ctx, `
SELECT
    policy_name,
    egress_policy_id
FROM agent_egress_policy
WHERE agent_id = @id
`, pgx.StrictNamedArgs{"id": uuid.UUID(owner)})
		require.NoError(t, err)
		defer rows.Close()
		got := map[string]*uuid.UUID{}
		for rows.Next() {
			var name string
			var id *uuid.UUID
			require.NoError(t, rows.Scan(&name, &id))
			got[name] = id
		}
		require.NoError(t, rows.Err())
		require.Equal(t, want, got)
	}
	pending := map[string]*uuid.UUID{"git": nil, "other": nil}
	check(a.ID, pending)
	policy := agents.EgressPolicy{ID: uuid.New(), Destinations: []agents.Destination{{Origin: "https://example.org"}}}
	require.NoError(t, savePolicy("git", &policy))
	first := policy.ID
	linked := map[string]*uuid.UUID{"git": &first, "other": nil}
	check(a.ID, linked)
	check(b.ID, linked)
	require.NoError(t, saveAgent("one", nil))
	policy.ID = uuid.New()
	require.NoError(t, savePolicy("git", &policy))
	check(a.ID, linked)
	check(b.ID, map[string]*uuid.UUID{"git": &policy.ID, "other": nil})
	require.NoError(t, savePolicy("git", nil))
	check(a.ID, linked)
	check(b.ID, pending)
	other := policy
	other.ID = uuid.New()
	require.NoError(t, savePolicy("other", &other))
	check(b.ID, pending)
	b.EgressPolicies = nil
	require.NoError(t, saveAgent("two", &b))
	check(b.ID, map[string]*uuid.UUID{})
	check(a.ID, linked)
	require.NoError(t, savePolicy("git", &policy))
	require.NoError(t, saveAgent("one", &a))
	check(a.ID, map[string]*uuid.UUID{"git": &policy.ID, "other": nil})
	keys, err := agentdb.NewQueries(pool).Active(ctx, "team")
	require.NoError(t, err)
	require.Contains(t, keys, agents.Key{Kind: "EgressPolicy", Name: "git"})
}

func TestPromptLibraries(t *testing.T) {
	ctx := t.Context()
	pool := postgrestest.Pool(t)
	repo := agentdb.NewRepository(pool)
	saveTemplate := resourceWriter(ctx, pool, "team", repo.SaveTemplate)
	saveLibrary := resourceWriter(ctx, pool, "team", repo.SaveLibrary)
	template := agents.AgentTemplate{ID: uuid.New(), PromptFrom: &agents.PromptReference{Library: "common", Key: "system"}, PromptSources: []agents.PromptSource{{Name: "common", Alias: "shared"}}}
	require.NoError(t, saveTemplate("first", &template))
	template.ID = uuid.New()
	require.NoError(t, saveTemplate("second", &template))
	check := func(entries, libraries int, body string) {
		t.Helper()
		var linked, sources int
		var text string
		require.NoError(t, pool.QueryRow(ctx, `
SELECT
    count(t.system_prompt_entry_id),
    count(s.prompt_library_id),
    coalesce(max(e.body), '')
FROM agent_templates AS t
JOIN template_prompt_sources AS s ON s.agent_template_id = t.id
LEFT JOIN prompt_entries AS e ON e.id = t.system_prompt_entry_id
WHERE s.alias = 'shared'
`).Scan(&linked, &sources, &text))
		require.Equal(t, entries, linked)
		require.Equal(t, libraries, sources)
		require.Equal(t, body, text)
	}
	check(0, 0, "")
	library := agents.PromptLibrary{Entries: map[string]string{"system": "first", "other": "extra"}}
	require.NoError(t, saveLibrary("common", &library))
	check(2, 2, "first")
	entryID := func() uuid.UUID {
		t.Helper()
		var id uuid.UUID
		require.NoError(t, pool.QueryRow(ctx, `
SELECT e.id
FROM prompt_entries AS e
JOIN prompt_libraries AS l ON l.id = e.prompt_library_id
WHERE l.namespace = 'team'
  AND l.name = 'common'
  AND e.key = 'system'
`).Scan(&id))
		return id
	}
	id := entryID()
	library.Entries["system"] = "changed"
	require.NoError(t, saveLibrary("common", &library))
	check(2, 2, "changed")
	delete(library.Entries, "system")
	require.NoError(t, saveLibrary("common", &library))
	check(0, 2, "")
	require.NoError(t, saveLibrary("common", nil))
	check(0, 0, "")
	var previous string
	require.NoError(t, pool.QueryRow(ctx, `
SELECT body
FROM prompt_entries
WHERE id = @id
  AND archived_at IS NOT NULL
`, pgx.StrictNamedArgs{"id": id}).Scan(&previous))
	require.Equal(t, "changed", previous)
	library.Entries["system"] = "restored"
	require.NoError(t, saveLibrary("common", &library))
	check(2, 2, "restored")
	require.Equal(t, id, entryID())
	_, err := pool.Exec(ctx, `
ALTER TABLE prompt_entries
ADD CONSTRAINT reject_body
CHECK (body <> 'fail') NOT VALID`)
	require.NoError(t, err)
	library.Entries = map[string]string{"system": "changed again", "bad": "fail"}
	require.Error(t, saveLibrary("common", &library))
	check(2, 2, "restored")
	template.SystemPrompt = "direct"

	template.PromptFrom = nil
	template.PromptSources = nil
	require.NoError(t, saveTemplate("second", &template))
	check(1, 1, "restored")
	var direct string
	require.NoError(t, pool.QueryRow(ctx, `
SELECT system_prompt
FROM agent_templates
WHERE name = 'second'
  AND system_prompt_entry_id IS NULL
`).Scan(&direct))
	require.Equal(t, "direct", direct)
}

func TestMCPDiscoveryAndBindings(t *testing.T) {
	ctx := t.Context()
	pool := postgrestest.Pool(t)
	repo := agentdb.NewRepository(pool)
	saveTemplate := resourceWriter(ctx, pool, "team", repo.SaveTemplate)
	saveDiscovery := func(servers []agents.MCPServer) error {
		return writeCatalogue(ctx, pool, func(tx context.Context) error { return repo.SaveDiscovery(tx, "team", servers) })
	}

	template := agents.AgentTemplate{ID: uuid.New(), MCP: []agents.MCPBinding{
		{Namespace: "team", GroupKind: "Service", Name: "shared", RequireApproval: true, Tools: []string{"missing"}},
		{Namespace: "team", GroupKind: "RemoteMCPServer.api.kagent.dev", Name: "shared"},
		{Namespace: "outside", GroupKind: "Service", Name: "shared"},
	}, Subagents: []agents.Subagent{{Alias: "review", Template: "child", Mode: "AsTool"}}}
	require.NoError(t, saveTemplate("parent", &template))
	check := func(links int, child *uuid.UUID) {
		t.Helper()
		var count int
		var target *uuid.UUID
		require.NoError(t, pool.QueryRow(ctx, `
SELECT
    count(b.mcp_server_id),
    a.target_template_id
FROM template_mcp_bindings AS b
JOIN template_subagents AS a USING (agent_template_id)
LEFT JOIN template_tool_selections AS t ON t.agent_template_id = b.agent_template_id AND t.position = b.position
WHERE a.alias = 'review'
  AND a.mode = 'AsTool'
  AND (
      (b.require_approval AND NOT b.all_tools AND t.name = 'missing')
      OR (NOT b.require_approval AND b.all_tools AND t.name IS NULL)
  )
GROUP BY a.target_template_id
HAVING count(*) = 3
`).Scan(&count, &target))
		require.Equal(t, links, count)
		require.Equal(t, child, target)
	}
	check(0, nil)
	servers := []agents.MCPServer{
		{GroupKind: "Service", Name: "shared", Tools: []agents.MCPTool{{Name: "read", Description: "first"}}},
		{GroupKind: "RemoteMCPServer.api.kagent.dev", Name: "shared", Tools: []agents.MCPTool{{Name: "read", Description: "remote"}}},
		{GroupKind: "Service", Name: "empty"},
	}
	require.NoError(t, saveDiscovery(servers))
	child := agents.AgentTemplate{ID: uuid.New()}
	require.NoError(t, saveTemplate("child", &child))
	check(2, &child.ID)
	type identity struct {
		server, tool uuid.UUID
		version      string
	}
	inspect := func(description string, archived bool) identity {
		t.Helper()
		var id identity
		var body string
		var gone bool
		require.NoError(t, pool.QueryRow(ctx, `
SELECT
    s.id,
    t.id,
    t.xmin::text,
    t.description,
    t.archived_at IS NOT NULL
FROM mcp_tools AS t
JOIN mcp_servers AS s ON s.id = t.mcp_server_id
WHERE s.namespace = 'team'
  AND s.name = 'shared'
  AND s.group_kind = 'Service'
  AND t.name = 'read'
`).Scan(&id.server, &id.tool, &id.version, &body, &gone))
		require.Equal(t, description, body)
		require.Equal(t, archived, gone)
		return id
	}
	original := inspect("first", false)
	require.NoError(t, saveDiscovery(servers))
	require.Equal(t, original, inspect("first", false))
	_, err := pool.Exec(ctx, `
ALTER TABLE mcp_tools
ADD CONSTRAINT reject_tool
CHECK (description <> 'fail') NOT VALID`)
	require.NoError(t, err)
	servers[0].Tools[0].Description = "fail"
	require.Error(t, saveDiscovery(servers[:1]))
	check(2, &child.ID)
	inspect("first", false)
	servers[0].Tools[0].Description = "updated"
	require.NoError(t, saveDiscovery(servers))
	require.Equal(t, original.tool, inspect("updated", false).tool)
	require.NoError(t, saveDiscovery(servers[1:]))
	check(1, &child.ID)
	var remote string
	require.NoError(t, pool.QueryRow(ctx, `
SELECT t.description
FROM template_mcp_bindings AS b
JOIN mcp_tools AS t ON t.mcp_server_id = b.mcp_server_id
WHERE b.agent_template_id = @template
  AND b.group_kind = 'RemoteMCPServer.api.kagent.dev'
  AND t.name = 'read'
  AND t.archived_at IS NULL
`, pgx.StrictNamedArgs{"template": template.ID}).Scan(&remote))
	require.Equal(t, "remote", remote)
	servers[0].Tools = nil
	require.NoError(t, saveDiscovery(servers))
	inspect("updated", true)
	check(2, &child.ID)
	require.NoError(t, saveDiscovery(nil))
	require.NoError(t, saveTemplate("child", nil))
	check(0, nil)
	servers[0].Tools = []agents.MCPTool{{Name: "read", Description: "restored"}}
	require.NoError(t, saveDiscovery(servers))
	restored := inspect("restored", false)
	require.Equal(t, original.server, restored.server)
	require.Equal(t, original.tool, restored.tool)
	child.ID = uuid.New()
	require.NoError(t, saveTemplate("child", &child))
	require.NoError(t, saveTemplate("parent", &template))
	check(2, &child.ID)
	template.Subagents = append(template.Subagents, agents.Subagent{Alias: "review", Template: "second", Mode: "Handoff"})
	require.NoError(t, saveTemplate("parent", &template))
	var targets []string
	require.NoError(t, pool.QueryRow(ctx, `
SELECT array_agg(target_name ORDER BY target_name)
FROM template_subagents
WHERE agent_template_id = @template
  AND alias = 'review'
`, pgx.StrictNamedArgs{"template": template.ID}).Scan(&targets))
	require.Equal(t, []string{"child", "second"}, targets)
	template.MCP = nil
	template.Subagents = nil
	require.NoError(t, saveTemplate("parent", &template))
	var count int
	require.NoError(t, pool.QueryRow(ctx, `
SELECT
    (SELECT count(*) FROM template_mcp_bindings)
  + (SELECT count(*) FROM template_tool_selections)
  + (SELECT count(*) FROM template_subagents)
`).Scan(&count))
	require.Zero(t, count)
}

func TestReplacementTemplateOwnsSeparateToolSelections(t *testing.T) {
	ctx := t.Context()
	pool := postgrestest.Pool(t)
	repo := agentdb.NewRepository(pool)
	saveTemplate := resourceWriter(ctx, pool, "team", repo.SaveTemplate)
	binding := agents.MCPBinding{Namespace: "team", Name: "files", GroupKind: "Service", Tools: []string{"read"}}
	original := agents.AgentTemplate{ID: uuid.New(), MCP: []agents.MCPBinding{binding}}
	require.NoError(t, saveTemplate("review", &original))
	require.NoError(t, saveTemplate("review", nil))
	binding.Tools = []string{"write"}
	replacement := agents.AgentTemplate{ID: uuid.New(), MCP: []agents.MCPBinding{binding}}
	require.NoError(t, saveTemplate("review", &replacement))
	for _, want := range []struct {
		id       uuid.UUID
		archived bool
		tools    []string
	}{
		{original.ID, true, []string{"read"}}, {replacement.ID, false, []string{"write"}},
	} {
		var archived bool
		var tools []string
		require.NoError(t, pool.QueryRow(ctx, `
SELECT t.archived_at IS NOT NULL, array_agg(s.name ORDER BY s.name)
FROM agent_templates t
JOIN template_tool_selections s ON s.agent_template_id=t.id
WHERE t.id=@id
GROUP BY t.id`, pgx.StrictNamedArgs{"id": want.id}).Scan(&archived, &tools))
		require.Equal(t, want.archived, archived)
		require.Equal(t, want.tools, tools)
	}
}
