CREATE TABLE egress_policies (
    id uuid PRIMARY KEY,
    namespace text NOT NULL CHECK (namespace <> ''),
    name text NOT NULL CHECK (name <> ''),
    destinations jsonb NOT NULL CHECK (jsonb_typeof(destinations) = 'array'),
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz
);
COMMENT ON COLUMN egress_policies.id IS 'kagent EgressPolicy resource UID';
CREATE UNIQUE INDEX active_policy_name
    ON egress_policies(namespace, name)
    WHERE archived_at IS NULL;

CREATE TABLE agent_egress_policy (
    agent_id uuid NOT NULL REFERENCES agents(id),
    policy_name text NOT NULL CHECK (policy_name <> ''),
    external_kind text,
    egress_policy_id uuid REFERENCES egress_policies(id),
    PRIMARY KEY (agent_id, policy_name),
    UNIQUE (agent_id, egress_policy_id),
    CHECK (external_kind IS NULL OR egress_policy_id IS NULL)
);
CREATE INDEX grants_by_policy_name ON agent_egress_policy(policy_name);
CREATE INDEX grants_by_policy ON agent_egress_policy(egress_policy_id);
