//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/agents"
	agentdb "github.com/ember-workbench/briquettes/internal/agents/postgres"
	"github.com/ember-workbench/briquettes/internal/apperr"
	"github.com/ember-workbench/briquettes/tests/fixtures/postgrestest"
)

func TestAgentProfiles(t *testing.T) {
	ctx := t.Context()
	pool := postgrestest.Pool(t)
	repo := agentdb.NewRepository(pool)
	q := agentdb.NewQueries(pool)
	save := resourceWriter(ctx, pool, "workspace", repo.SaveAgent)
	a := agents.Agent{ID: agents.ID(uuid.New()), HarnessName: "harness", TemplateName: "template",
		Conditions: []agents.Condition{{Type: "Ready", Status: "True"}}}
	require.NoError(t, save("same-name", &a))
	p, err := q.GetAgent(ctx, "workspace", a.ID)
	require.NoError(t, err)
	require.False(t, p.ConfigurationAvailable)
	require.Equal(t, "harness", p.Summary.Harness)
	require.Equal(t, agents.Ready, p.Summary.Readiness)
	require.NoError(t, resourceWriter(ctx, pool, "workspace", repo.SaveHarness)("harness", &agents.Harness{ID: uuid.New(), Runtime: "codex"}))
	require.NoError(t, resourceWriter(ctx, pool, "workspace", repo.SaveTemplate)("template", &agents.AgentTemplate{
		ID: uuid.New(), Description: "Current configuration", Model: &agents.ModelReference{Namespace: "workspace", Name: "primary"},
	}))
	p, err = q.GetAgent(ctx, "workspace", a.ID)
	require.NoError(t, err)
	require.False(t, p.ModelAvailable)
	require.Equal(t, "primary", p.Summary.Model)
	require.NoError(t, resourceWriter(ctx, pool, "workspace", repo.SaveModel)("primary", &agents.ModelConfig{ID: uuid.New(), Provider: "openai", Model: "gpt-model"}))
	p, err = q.GetAgent(ctx, "workspace", a.ID)
	require.NoError(t, err)
	require.True(t, p.ConfigurationAvailable)
	require.True(t, p.HarnessAvailable)
	require.True(t, p.ModelAvailable)
	require.Equal(t, "gpt-model", p.Summary.Model)
	replacement := a
	replacement.ID = agents.ID(uuid.New())
	require.NoError(t, save("same-name", &replacement))
	p, err = q.GetAgent(ctx, "workspace", a.ID)
	require.NoError(t, err)
	require.True(t, p.Summary.Archived)
	active, err := q.ListAgents(ctx, "workspace", false)
	require.NoError(t, err)
	require.Len(t, active, 1)
	require.Equal(t, replacement.ID, active[0].ID)
	all, err := q.ListAgents(ctx, "workspace", true)
	require.NoError(t, err)
	require.Len(t, all, 2)
	_, err = q.GetAgent(ctx, "other", a.ID)
	require.ErrorIs(t, err, apperr.ErrNotFound)
	other, err := q.ListAgents(ctx, "other", true)
	require.NoError(t, err)
	require.Empty(t, other)
}

func TestProfileInstructions(t *testing.T) {
	ctx := t.Context()
	pool := postgrestest.Pool(t)
	repo := agentdb.NewRepository(pool)
	q := agentdb.NewQueries(pool)
	saveTemplate := resourceWriter(ctx, pool, "workspace", repo.SaveTemplate)
	saveLibrary := resourceWriter(ctx, pool, "workspace", repo.SaveLibrary)
	a := agents.Agent{ID: agents.ID(uuid.New()), HarnessName: "runtime", TemplateName: "instructions"}
	template := agents.AgentTemplate{ID: uuid.New(), SystemPrompt: "# Direct instructions", PromptSources: []agents.PromptSource{{Name: "handbook", Alias: "guide"}, {Name: "missing"}}}
	require.NoError(t, saveTemplate("instructions", &template))
	require.NoError(t, resourceWriter(ctx, pool, "workspace", repo.SaveAgent)("writer", &a))
	p, err := q.GetAgent(ctx, "workspace", a.ID)
	require.NoError(t, err)
	require.True(t, p.Instructions.Available)
	require.Equal(t, "# Direct instructions", p.Instructions.Body)
	require.Len(t, p.PromptSources, 2)
	require.False(t, p.PromptSources[0].Available)
	require.NoError(t, saveLibrary("handbook", &agents.PromptLibrary{Entries: map[string]string{"system": "# Referenced instructions", "empty": ""}}))
	template.SystemPrompt = ""
	template.PromptFrom = &agents.PromptReference{Library: "handbook", Key: "system"}
	require.NoError(t, saveTemplate("instructions", &template))
	p, err = q.GetAgent(ctx, "workspace", a.ID)
	require.NoError(t, err)
	require.Equal(t, "# Referenced instructions", p.Instructions.Body)
	require.Equal(t, "handbook", p.Instructions.Library)
	require.True(t, p.Instructions.Available)
	require.True(t, p.PromptSources[0].Available)
	require.Equal(t, "guide", p.PromptSources[0].Alias)
	require.Len(t, p.PromptSources[0].Entries, 2)
	require.Equal(t, "empty", p.PromptSources[0].Entries[0].Key)
	require.Empty(t, p.PromptSources[0].Entries[0].Body)
	require.False(t, p.PromptSources[1].Available)
	require.NoError(t, saveLibrary("handbook", nil))
	p, err = q.GetAgent(ctx, "workspace", a.ID)
	require.NoError(t, err)
	require.False(t, p.Instructions.Available)
	require.Equal(t, "handbook", p.Instructions.Library)
	require.False(t, p.PromptSources[0].Available)
	template.PromptFrom = nil
	require.NoError(t, saveTemplate("instructions", &template))
	p, err = q.GetAgent(ctx, "workspace", a.ID)
	require.NoError(t, err)
	require.False(t, p.Instructions.Available)
	require.Empty(t, p.Instructions.Library)
}

func TestProfileCapabilities(t *testing.T) {
	ctx := t.Context()
	pool := postgrestest.Pool(t)
	repo := agentdb.NewRepository(pool)
	q := agentdb.NewQueries(pool)
	template := agents.AgentTemplate{ID: uuid.New(), Skills: []string{"engineering-quality"}, MCP: []agents.MCPBinding{
		{Namespace: "workspace", GroupKind: "RemoteMCPServer", Name: "tools", Tools: []string{"read", "missing"}, RequireApproval: true},
		{Namespace: "workspace", GroupKind: "RemoteMCPServer", Name: "tools"},
		{Namespace: "outside", GroupKind: "RemoteMCPServer", Name: "missing"},
	}, Subagents: []agents.Subagent{{Alias: "editor", Template: "missing", Mode: "AsTool"}}}
	require.NoError(t, resourceWriter(ctx, pool, "workspace", repo.SaveTemplate)("capable", &template))
	a := agents.Agent{ID: agents.ID(uuid.New()), HarnessName: "runtime", TemplateName: "capable"}
	require.NoError(t, resourceWriter(ctx, pool, "workspace", repo.SaveAgent)("agent", &a))
	require.NoError(t, writeCatalogue(ctx, pool, func(tx context.Context) error {
		return repo.SaveDiscovery(tx, "workspace", []agents.MCPServer{{GroupKind: "RemoteMCPServer", Name: "tools", Tools: []agents.MCPTool{{Name: "read", Description: "Read documents"}, {Name: "future", Description: "New advertisement"}}}})
	}))
	p, err := q.GetAgent(ctx, "workspace", a.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"engineering-quality"}, p.Skills)
	require.Len(t, p.ToolServers, 3)
	require.False(t, p.ToolServers[0].AllTools)
	require.True(t, p.ToolServers[0].RequireApproval)
	require.Equal(t, []agents.Tool{{Name: "missing", Available: false}, {Name: "read", Description: "Read documents", Available: true}}, p.ToolServers[0].Tools)
	require.True(t, p.ToolServers[1].AllTools)
	require.Len(t, p.ToolServers[1].Tools, 2)
	require.False(t, p.ToolServers[2].Available)
	require.Equal(t, "missing", p.ToolServers[2].Name)
	require.Equal(t, []agents.SubagentView{{Alias: "editor", Target: "missing", Mode: "AsTool"}}, p.Subagents)
	require.NoError(t, writeCatalogue(ctx, pool, func(tx context.Context) error { return repo.SaveDiscovery(tx, "workspace", nil) }))
	p, err = q.GetAgent(ctx, "workspace", a.ID)
	require.NoError(t, err)
	require.False(t, p.ToolServers[0].Available)
	require.Len(t, p.ToolServers[0].Tools, 2)
	require.Empty(t, p.ToolServers[1].Tools)
	template.Skills = nil
	template.MCP = nil
	template.Subagents = nil
	require.NoError(t, resourceWriter(ctx, pool, "workspace", repo.SaveTemplate)("capable", &template))
	p, err = q.GetAgent(ctx, "workspace", a.ID)
	require.NoError(t, err)
	require.True(t, p.ConfigurationAvailable)
	require.Empty(t, p.Skills)
	require.Empty(t, p.ToolServers)
	require.Empty(t, p.Subagents)
}

func TestProfileNetworkPolicies(t *testing.T) {
	ctx := t.Context()
	pool := postgrestest.Pool(t)
	repo := agentdb.NewRepository(pool)
	q := agentdb.NewQueries(pool)
	a := agents.Agent{ID: agents.ID(uuid.New()), HarnessName: "runtime", EgressPolicies: []agents.PolicyReference{
		{Name: "documentation"}, {Name: "missing"}, {Name: "external", ExternalKind: "ExternalGrant"},
	}, Conditions: []agents.Condition{{Type: "Ready", Status: "True"}, {Type: "EgressPoliciesApplied", Status: "False", Message: "missing workspace/grant"}},
		Warnings: []string{"private workspace warning"}, DesiredRevision: "next", LatestSuccessfulRevision: "previous"}
	save := resourceWriter(ctx, pool, "workspace", repo.SaveAgent)
	require.NoError(t, save("agent", &a))
	require.NoError(t, resourceWriter(ctx, pool, "workspace", repo.SavePolicy)("documentation", &agents.EgressPolicy{ID: uuid.New(), Destinations: []agents.Destination{{Origin: "https://docs.example.com", Headers: []string{"Authorization", "X-Project"}}}}))
	p, err := q.GetAgent(ctx, "workspace", a.ID)
	require.NoError(t, err)
	require.Equal(t, agents.Ready, p.Summary.Readiness)
	require.Len(t, p.NetworkPolicies, 3)
	require.Equal(t, agents.NetworkPolicy{Name: "documentation", Available: true, Destinations: []agents.Destination{{Origin: "https://docs.example.com", Headers: []string{"Authorization", "X-Project"}}}}, p.NetworkPolicies[0])
	require.False(t, p.NetworkPolicies[1].Available)
	require.Equal(t, "external", p.NetworkPolicies[1].Name)
	require.False(t, p.NetworkPolicies[2].Available)
	require.Equal(t, []agents.Notice{agents.NetworkAccessUnconfirmed, agents.ConfigurationWarning}, p.Notices)
	require.True(t, p.PreviousRevisionPrepared)
	a.EgressPolicies = nil
	require.NoError(t, save("agent", &a))
	p, err = q.GetAgent(ctx, "workspace", a.ID)
	require.NoError(t, err)
	require.Empty(t, p.NetworkPolicies)
}

func TestProfileReadiness(t *testing.T) {
	ctx := t.Context()
	pool := postgrestest.Pool(t)
	repo := agentdb.NewRepository(pool)
	q := agentdb.NewQueries(pool)
	save := resourceWriter(ctx, pool, "workspace", repo.SaveAgent)
	a := agents.Agent{
		ID: agents.ID(uuid.New()), HarnessName: "runtime", Generation: 1, ObservedGeneration: 1,
		Conditions: []agents.Condition{{Type: "Ready", Status: "True", ObservedGeneration: 1}},
	}
	check := func(want agents.Readiness) {
		t.Helper()
		profile, err := q.GetAgent(ctx, "workspace", a.ID)
		require.NoError(t, err)
		require.Equal(t, want, profile.Summary.Readiness)
		require.Empty(t, profile.Notices)
		list, err := q.ListAgents(ctx, "workspace", false)
		require.NoError(t, err)
		require.Len(t, list, 1)
		require.Equal(t, want, list[0].Readiness)
	}
	require.NoError(t, save("review", &a))
	check(agents.Ready)
	// A metadata-only generation change must invalidate the old Ready condition.
	a.Generation = 2
	require.NoError(t, save("review", &a))
	check(agents.Pending)
	a.ObservedGeneration = 2
	a.Conditions[0].ObservedGeneration = 2
	require.NoError(t, save("review", &a))
	check(agents.Ready)
	// Legacy rows have no current generation until the next catalogue observation.
	_, err := pool.Exec(ctx, "UPDATE agents SET generation = NULL WHERE id = @id", pgx.StrictNamedArgs{"id": a.ID})
	require.NoError(t, err)
	check(agents.Unknown)
}
