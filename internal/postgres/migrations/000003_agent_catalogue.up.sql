CREATE TABLE harnesses (
    id uuid PRIMARY KEY,
    namespace text NOT NULL CHECK (namespace <> ''),
    name text NOT NULL CHECK (name <> ''),
    runtime text NOT NULL CHECK (runtime <> ''),
    workload_image text NOT NULL,
    conditions jsonb NOT NULL CHECK (jsonb_typeof(conditions) = 'array'),
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz
);
COMMENT ON COLUMN harnesses.id IS 'kagent Harness resource UID';
CREATE UNIQUE INDEX active_harness_name ON harnesses(namespace, name) WHERE archived_at IS NULL;

CREATE TABLE agents (
    id uuid PRIMARY KEY,
    namespace text NOT NULL CHECK (namespace <> ''),
    name text NOT NULL CHECK (name <> ''),
    harness_id uuid NOT NULL REFERENCES harnesses(id),
    observed_generation bigint NOT NULL,
    desired_revision text NOT NULL,
    latest_successful_revision text NOT NULL,
    workload_image text NOT NULL,
    warnings text[] NOT NULL,
    conditions jsonb NOT NULL CHECK (jsonb_typeof(conditions) = 'array'),
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz
);
COMMENT ON COLUMN agents.id IS 'kagent Agent resource UID';
CREATE UNIQUE INDEX active_agent_name ON agents(namespace, name) WHERE archived_at IS NULL;
CREATE INDEX agents_by_harness ON agents(harness_id);
