CREATE TABLE prompt_libraries (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    namespace text NOT NULL CHECK (namespace <> ''),
    name text NOT NULL CHECK (name <> ''),
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz,
    UNIQUE (namespace, name)
);
COMMENT ON COLUMN prompt_libraries.id IS 'Briquettes UUID stable across backing ConfigMap replacement';

CREATE TABLE prompt_entries (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    prompt_library_id uuid NOT NULL REFERENCES prompt_libraries(id),
    key text NOT NULL CHECK (key <> ''),
    body text NOT NULL,
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz,
    UNIQUE (prompt_library_id, key)
);
COMMENT ON COLUMN prompt_entries.id IS 'Briquettes UUID stable across text edits and restoration';

ALTER TABLE agent_templates
    ADD COLUMN system_prompt text,
    ADD COLUMN prompt_library_name text CHECK (prompt_library_name <> ''),
    ADD COLUMN prompt_key text CHECK (prompt_key <> ''),
    ADD COLUMN system_prompt_entry_id uuid REFERENCES prompt_entries(id),
    ADD CHECK ((prompt_library_name IS NULL) = (prompt_key IS NULL)),
    ADD CHECK (system_prompt IS NULL OR prompt_key IS NULL),
    ADD CHECK (system_prompt_entry_id IS NULL OR prompt_key IS NOT NULL);
CREATE INDEX templates_by_prompt_name ON agent_templates(namespace, prompt_library_name);
CREATE INDEX templates_by_prompt_entry ON agent_templates(system_prompt_entry_id);

CREATE TABLE template_prompt_sources (
    agent_template_id uuid NOT NULL REFERENCES agent_templates(id),
    library_name text NOT NULL CHECK (library_name <> ''),
    alias text,
    prompt_library_id uuid REFERENCES prompt_libraries(id),
    PRIMARY KEY (agent_template_id, library_name)
);
CREATE INDEX sources_by_library_name ON template_prompt_sources(library_name);
CREATE INDEX sources_by_library ON template_prompt_sources(prompt_library_id);
