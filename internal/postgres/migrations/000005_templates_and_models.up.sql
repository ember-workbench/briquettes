CREATE TABLE agent_templates (
    id uuid PRIMARY KEY,
    namespace text NOT NULL CHECK (namespace <> ''),
    name text NOT NULL CHECK (name <> ''),
    description text NOT NULL,
    skills text[] NOT NULL,
    structured_output boolean NOT NULL,
    strict_output boolean NOT NULL,
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz
);
COMMENT ON COLUMN agent_templates.id IS 'kagent AgentTemplate resource UID';
CREATE UNIQUE INDEX active_template_name ON agent_templates(namespace, name) WHERE archived_at IS NULL;

ALTER TABLE agents
    ADD COLUMN agent_template_name text CHECK (agent_template_name <> ''),
    ADD COLUMN agent_template_id uuid REFERENCES agent_templates(id),
    ADD CHECK (agent_template_id IS NULL OR agent_template_name IS NOT NULL);
CREATE INDEX agents_by_template ON agents(agent_template_id);
CREATE INDEX active_agents_by_template_name ON agents(namespace, agent_template_name) WHERE archived_at IS NULL;

CREATE TABLE model_configs (
    id uuid PRIMARY KEY,
    namespace text NOT NULL CHECK (namespace <> ''),
    name text NOT NULL CHECK (name <> ''),
    provider text NOT NULL CHECK (provider <> ''),
    model text NOT NULL CHECK (model <> ''),
    observed_generation bigint NOT NULL,
    conditions jsonb NOT NULL CHECK (jsonb_typeof(conditions) = 'array'),
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz
);
COMMENT ON COLUMN model_configs.id IS 'kagent ModelConfig resource UID';
CREATE UNIQUE INDEX active_model_name ON model_configs(namespace, name) WHERE archived_at IS NULL;

ALTER TABLE agent_templates
    ADD COLUMN model_namespace text CHECK (model_namespace <> ''),
    ADD COLUMN model_name text CHECK (model_name <> ''),
    ADD COLUMN external_model_kind text,
    ADD COLUMN model_config_id uuid REFERENCES model_configs(id),
    ADD CHECK ((model_name IS NULL) = (model_namespace IS NULL)),
    ADD CHECK (model_config_id IS NULL OR (
        model_name IS NOT NULL
        AND model_namespace = namespace
        AND external_model_kind IS NULL
    ));
CREATE INDEX templates_by_model ON agent_templates(model_config_id);

CREATE TABLE harness_models (
    harness_id uuid NOT NULL REFERENCES harnesses(id),
    purpose text NOT NULL CHECK (purpose IN ('memory', 'summarizer')),
    model_namespace text NOT NULL CHECK (model_namespace <> ''),
    model_name text NOT NULL CHECK (model_name <> ''),
    external_model_kind text,
    model_config_id uuid REFERENCES model_configs(id),
    PRIMARY KEY (harness_id, purpose)
);
CREATE INDEX harnesses_by_model ON harness_models(model_config_id);
