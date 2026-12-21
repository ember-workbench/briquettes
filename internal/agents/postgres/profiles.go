package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/ember-workbench/briquettes/internal/agents"
	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/pkg/pgxtx"
)

const summaryColumns = `
a.id, a.name, COALESCE(t.description, ''), a.archived_at IS NOT NULL,
a.harness_name, COALESCE(m.provider, ''),
COALESCE(NULLIF(m.model, ''), t.model_name, ''),
a.generation, a.conditions
`

// Retained foreign keys preserve archived identity links. Never resolve an archived
// Agent by today's occupant of its declared name.
const profileJoins = `
FROM agents AS a
LEFT JOIN agent_templates AS t ON t.id = a.agent_template_id
LEFT JOIN harnesses AS h ON h.id = a.harness_id
LEFT JOIN model_configs AS m ON m.id = t.model_config_id
`

const instructionColumns = `
jsonb_build_object(
 'Body', COALESCE(t.system_prompt, pe.body, ''),
 'Library', COALESCE(t.prompt_library_name, ''), 'Key', COALESCE(t.prompt_key, ''),
 'Available', t.system_prompt IS NOT NULL OR (pe.id IS NOT NULL AND pe.archived_at IS NULL)
),
COALESCE((SELECT jsonb_agg(jsonb_build_object(
 'Name', ps.library_name, 'Alias', COALESCE(ps.alias, ''),
 'Available', pl.id IS NOT NULL AND pl.archived_at IS NULL,
 'Entries', COALESCE((SELECT jsonb_agg(jsonb_build_object(
   'Body', e.body, 'Key', e.key
 ) ORDER BY e.key) FROM prompt_entries AS e WHERE e.prompt_library_id = pl.id
 AND e.archived_at IS NULL AND pl.archived_at IS NULL), '[]'::jsonb)
) ORDER BY ps.library_name) FROM template_prompt_sources AS ps
LEFT JOIN prompt_libraries AS pl ON pl.id = ps.prompt_library_id
WHERE ps.agent_template_id = t.id), '[]'::jsonb)
`

const capabilityColumns = `
COALESCE(t.skills, '{}'::text[]),
COALESCE((SELECT jsonb_agg(jsonb_build_object(
 'Name', b.server_name,
 'Available', s.id IS NOT NULL AND s.archived_at IS NULL,
 'AllTools', b.all_tools, 'RequireApproval', b.require_approval,
 'Tools', CASE WHEN b.all_tools THEN
   COALESCE((SELECT jsonb_agg(jsonb_build_object(
     'Name', mt.name, 'Description', mt.description, 'Available', true
   ) ORDER BY mt.name) FROM mcp_tools AS mt WHERE mt.mcp_server_id = s.id
     AND mt.archived_at IS NULL AND s.archived_at IS NULL), '[]'::jsonb)
 ELSE
   COALESCE((SELECT jsonb_agg(jsonb_build_object(
     'Name', sel.name, 'Description', COALESCE(mt.description, ''), 'Available', mt.id IS NOT NULL
   ) ORDER BY sel.name) FROM template_tool_selections AS sel
   LEFT JOIN mcp_tools AS mt ON mt.mcp_server_id = s.id AND mt.name = sel.name
     AND mt.archived_at IS NULL AND s.archived_at IS NULL
   WHERE sel.agent_template_id = b.agent_template_id AND sel.position = b.position), '[]'::jsonb)
 END
) ORDER BY b.position) FROM template_mcp_bindings AS b
LEFT JOIN mcp_servers AS s ON s.id = b.mcp_server_id
WHERE b.agent_template_id = t.id), '[]'::jsonb),
COALESCE((SELECT jsonb_agg(jsonb_build_object(
 'Alias', sa.alias, 'Target', sa.target_name, 'Mode', sa.mode,
 'Available', target.id IS NOT NULL AND target.archived_at IS NULL
) ORDER BY sa.position) FROM template_subagents AS sa
LEFT JOIN agent_templates AS target ON target.id = sa.target_template_id
WHERE sa.agent_template_id = t.id), '[]'::jsonb)
`

const networkColumns = `
COALESCE((SELECT jsonb_agg(jsonb_build_object(
 'Name', gp.policy_name,
 'Available', policy.id IS NOT NULL,
 'Destinations', COALESCE(policy.destinations, '[]'::jsonb)
) ORDER BY gp.policy_name) FROM agent_egress_policy AS gp
LEFT JOIN egress_policies AS policy ON policy.id = gp.egress_policy_id
WHERE gp.agent_id = a.id), '[]'::jsonb)
`

func scanSummary(row pgx.Row) (agents.Summary, error) {
	var s agents.Summary
	var generation *int64
	cs := []agents.Condition{}
	err := row.Scan(
		&s.ID,
		&s.Name,
		&s.Description,
		&s.Archived,
		&s.Harness,
		&s.Provider,
		&s.Model,
		&generation,
		&cs,
	)
	s.Readiness = agents.Unknown
	if generation != nil {
		s.Readiness = agents.ReportedReadiness(*generation, cs)
	}
	return s, err
}

// ListAgents reads active summaries, optionally including archived identities.
// namespace is supplied by server configuration, never by the browser.
func (db *Queries) ListAgents(ctx context.Context, namespace string, archived bool) ([]agents.Summary, error) {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return nil, postgres.Classify(err)
	}
	rows, err := conn.Query(ctx, "SELECT "+summaryColumns+profileJoins+`
WHERE a.namespace = @namespace AND (@archived OR a.archived_at IS NULL)
ORDER BY a.name, a.id
`, pgx.StrictNamedArgs{"namespace": namespace, "archived": archived})
	if err != nil {
		return nil, fmt.Errorf("list agent profiles: %w", postgres.Classify(err))
	}
	defer rows.Close()
	result := []agents.Summary{}
	for rows.Next() {
		s, err := scanSummary(rows)
		if err != nil {
			return nil, fmt.Errorf("read agent summary: %w", postgres.Classify(err))
		}
		result = append(result, s)
	}
	return result, postgres.Classify(rows.Err())
}

// GetAgent returns one namespace-scoped identity, including archived Agents.
func (db *Queries) GetAgent(ctx context.Context, namespace string, id agents.ID) (agents.Profile, error) {
	conn, err := pgxtx.Connection(ctx, db.pool)
	if err != nil {
		return agents.Profile{}, postgres.Classify(err)
	}
	// One statement provides a coherent view of the Agent and related resources.
	var p agents.Profile
	var generation *int64
	var conditions, modelConditions []agents.Condition
	var hasWarnings bool
	s := &p.Summary
	err = conn.QueryRow(ctx, "SELECT "+summaryColumns+`,
t.id IS NOT NULL, h.id IS NOT NULL, m.id IS NOT NULL,
cardinality(a.warnings) > 0,
a.latest_successful_revision <> '' AND a.latest_successful_revision <> a.desired_revision,
COALESCE(m.conditions, '[]'::jsonb),
`+instructionColumns+","+capabilityColumns+","+networkColumns+profileJoins+`
LEFT JOIN prompt_entries AS pe ON pe.id = t.system_prompt_entry_id AND pe.archived_at IS NULL
WHERE a.namespace = @namespace AND a.id = @id`,
		pgx.StrictNamedArgs{"namespace": namespace, "id": id}).Scan(
		&s.ID,
		&s.Name,
		&s.Description,
		&s.Archived,
		&s.Harness,
		&s.Provider,
		&s.Model,
		&generation,
		&conditions,
		&p.ConfigurationAvailable,
		&p.HarnessAvailable,
		&p.ModelAvailable,
		&hasWarnings,
		&p.PreviousRevisionPrepared,
		&modelConditions,
		&p.Instructions,
		&p.PromptSources,
		&p.Skills,
		&p.ToolServers,
		&p.Subagents,
		&p.NetworkPolicies,
	)
	if err != nil {
		return agents.Profile{}, fmt.Errorf("get agent profile: %w", postgres.Classify(err))
	}
	s.Readiness = agents.Unknown
	if generation != nil {
		s.Readiness = agents.ReportedReadiness(*generation, conditions)
	}
	p.Notices = agents.ReportedNotices(conditions, modelConditions, hasWarnings)
	return p, nil
}
