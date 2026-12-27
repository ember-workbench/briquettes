CREATE TABLE mcp_servers (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    namespace text NOT NULL CHECK (namespace <> ''),
    group_kind text NOT NULL CHECK (group_kind <> ''),
    name text NOT NULL CHECK (name <> ''),
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz,
    UNIQUE (namespace, group_kind, name)
);
COMMENT ON COLUMN mcp_servers.id IS 'Briquettes UUID for a logical endpoint across discovery refreshes';

CREATE TABLE mcp_tools (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    mcp_server_id uuid NOT NULL REFERENCES mcp_servers(id),
    name text NOT NULL CHECK (name <> ''),
    description text NOT NULL,
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz,
    UNIQUE (mcp_server_id, name)
);
COMMENT ON COLUMN mcp_tools.id IS 'Briquettes UUID for a tool name on one endpoint';

CREATE TABLE template_mcp_bindings (
    agent_template_id uuid NOT NULL REFERENCES agent_templates(id),
    position integer NOT NULL CHECK (position >= 0),
    server_namespace text NOT NULL CHECK (server_namespace <> ''),
    group_kind text NOT NULL CHECK (group_kind <> ''),
    server_name text NOT NULL CHECK (server_name <> ''),
    mcp_server_id uuid REFERENCES mcp_servers(id),
    all_tools boolean NOT NULL,
    require_approval boolean NOT NULL,
    PRIMARY KEY (agent_template_id, position)
);

CREATE TABLE template_tool_selections (
    agent_template_id uuid NOT NULL,
    position integer NOT NULL,
    name text NOT NULL CHECK (name <> ''),
    PRIMARY KEY (agent_template_id, position, name),
    FOREIGN KEY (agent_template_id, position)
        REFERENCES template_mcp_bindings(agent_template_id, position) ON DELETE CASCADE
);

CREATE TABLE template_subagents (
    agent_template_id uuid NOT NULL REFERENCES agent_templates(id),
    position integer NOT NULL CHECK (position >= 0),
    alias text NOT NULL CHECK (alias <> ''),
    mode text NOT NULL CHECK (mode IN ('AsTool', 'Handoff')),
    target_name text NOT NULL CHECK (target_name <> ''),
    target_template_id uuid REFERENCES agent_templates(id),
    PRIMARY KEY (agent_template_id, position)
);
