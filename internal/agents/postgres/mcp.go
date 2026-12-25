package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/ember-workbench/briquettes/internal/agents"
	"github.com/ember-workbench/briquettes/internal/postgres"
	"github.com/ember-workbench/briquettes/pkg/pgxtx"
)

const reconcileMCPServers = `
WITH observed AS (
    SELECT kind, name
    FROM jsonb_to_recordset(@servers::jsonb) AS x(kind text, name text)
), removed AS (
    UPDATE mcp_servers AS s
    SET archived_at = now()
    WHERE s.namespace = @namespace
      AND s.archived_at IS NULL
      AND NOT EXISTS (
          SELECT 1
          FROM observed AS o
          WHERE o.kind = s.group_kind
            AND o.name = s.name
      )
)
INSERT INTO mcp_servers (
    namespace,
    group_kind,
    name
)
SELECT
    @namespace,
    kind,
    name
FROM observed
ON CONFLICT (namespace, group_kind, name) DO UPDATE
SET
    archived_at = NULL,
    last_seen_at = now()
WHERE mcp_servers.archived_at IS NOT NULL
`

const reconcileMCPTools = `
WITH observed AS (
    SELECT
        s.id AS server_id,
        x.name,
        x.description
    FROM jsonb_to_recordset(@tools::jsonb) AS x(
        kind text,
        server text,
        name text,
        description text
    )
    JOIN mcp_servers AS s
      ON s.namespace = @namespace
     AND s.group_kind = x.kind
     AND s.name = x.server
), removed AS (
    UPDATE mcp_tools AS t
    SET archived_at = now()
    FROM mcp_servers AS s
    WHERE s.namespace = @namespace
      AND s.id = t.mcp_server_id
      AND t.archived_at IS NULL
      AND NOT EXISTS (
          SELECT 1
          FROM observed AS o
          WHERE o.server_id = s.id
            AND o.name = t.name
      )
)
INSERT INTO mcp_tools (
    mcp_server_id,
    name,
    description
)
SELECT
    server_id,
    name,
    description
FROM observed
ON CONFLICT (mcp_server_id, name) DO UPDATE
SET
    description = excluded.description,
    archived_at = NULL,
    last_seen_at = now()
WHERE mcp_tools.archived_at IS NOT NULL
   OR mcp_tools.description IS DISTINCT FROM excluded.description
`

const refreshMCPBindings = `
UPDATE template_mcp_bindings AS b
SET mcp_server_id = CASE WHEN s.archived_at IS NULL THEN s.id END
FROM agent_templates AS t, mcp_servers AS s
WHERE t.id = b.agent_template_id
  AND t.namespace = @namespace
  AND t.archived_at IS NULL
  AND s.namespace = t.namespace
  AND s.namespace = b.server_namespace
  AND s.group_kind = b.group_kind
  AND s.name = b.server_name
  AND b.mcp_server_id IS DISTINCT FROM CASE WHEN s.archived_at IS NULL THEN s.id END
`

const deleteSurplusMCPBindings = `
DELETE FROM template_mcp_bindings
WHERE agent_template_id = @template
  AND position >= @count
`

const upsertMCPBinding = `
INSERT INTO template_mcp_bindings AS b (
    agent_template_id,
    position,
    server_namespace,
    group_kind,
    server_name,
    mcp_server_id,
    all_tools,
    require_approval
) VALUES (
    @template,
    @position,
    @server_namespace,
    @kind,
    @name,
    (
        SELECT id
        FROM mcp_servers
        WHERE namespace = @namespace
          AND namespace = @server_namespace
          AND group_kind = @kind
          AND name = @name
          AND archived_at IS NULL
    ),
    @all_tools,
    @approval
)
ON CONFLICT (agent_template_id, position) DO UPDATE
SET
    server_namespace = excluded.server_namespace,
    group_kind = excluded.group_kind,
    server_name = excluded.server_name,
    mcp_server_id = excluded.mcp_server_id,
    all_tools = excluded.all_tools,
    require_approval = excluded.require_approval
WHERE b IS DISTINCT FROM excluded
`

const reconcileMCPToolSelections = `
WITH selected AS (
    SELECT unnest(@names::text[]) AS name
), removed AS (
    DELETE FROM template_tool_selections
    WHERE agent_template_id = @template
      AND position = @position
      AND name NOT IN (SELECT name FROM selected)
)
INSERT INTO template_tool_selections (
    agent_template_id,
    position,
    name
)
SELECT
    @template,
    @position,
    name
FROM selected
ON CONFLICT DO NOTHING
`

// SaveDiscovery reconciles the authorized namespace result in the caller's
// transaction. The natural keys keep IDs stable through archival and return.
func (db *Repository) SaveDiscovery(ctx context.Context, namespace string, servers []agents.MCPServer) error {
	tx, err := pgxtx.RequireTx(ctx, db.pool)
	if err != nil {
		return postgres.Classify(err)
	}
	endpoints, tools := observedMCPRows(servers)
	_, err = tx.Exec(ctx, reconcileMCPServers, pgx.StrictNamedArgs{"namespace": namespace, "servers": endpoints})
	if err != nil {
		return postgres.Classify(err)
	}
	_, err = tx.Exec(ctx, reconcileMCPTools, pgx.StrictNamedArgs{"namespace": namespace, "tools": tools})
	if err != nil {
		return postgres.Classify(err)
	}
	_, err = tx.Exec(ctx, refreshMCPBindings, pgx.StrictNamedArgs{"namespace": namespace})
	return postgres.Classify(err)
}

type observedMCPServer struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

type observedMCPTool struct {
	Kind        string `json:"kind"`
	Server      string `json:"server"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

func observedMCPRows(servers []agents.MCPServer) ([]observedMCPServer, []observedMCPTool) {
	endpoints := make([]observedMCPServer, 0, len(servers))
	tools := make([]observedMCPTool, 0)
	for _, server := range servers {
		endpoints = append(endpoints, observedMCPServer{Kind: server.GroupKind, Name: server.Name})
		for _, tool := range server.Tools {
			tools = append(tools, observedMCPTool{
				Kind:        server.GroupKind,
				Server:      server.Name,
				Name:        tool.Name,
				Description: tool.Description,
			})
		}
	}
	return endpoints, tools
}

func saveBindings(ctx context.Context, tx pgx.Tx, namespace string, t *agents.AgentTemplate) error {
	_, err := tx.Exec(ctx, deleteSurplusMCPBindings, pgx.StrictNamedArgs{"template": t.ID, "count": len(t.MCP)})
	if err != nil {
		return err
	}
	for position, b := range t.MCP {
		_, err = tx.Exec(ctx, upsertMCPBinding, pgx.StrictNamedArgs{
			"template":         t.ID,
			"position":         position,
			"server_namespace": b.Namespace,
			"namespace":        namespace,
			"kind":             b.GroupKind,
			"name":             b.Name,
			"all_tools":        len(b.Tools) == 0,
			"approval":         b.RequireApproval,
		})
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, reconcileMCPToolSelections, pgx.StrictNamedArgs{"template": t.ID, "position": position, "names": b.Tools})
		if err != nil {
			return err
		}
	}
	return nil
}
