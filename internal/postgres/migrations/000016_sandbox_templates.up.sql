CREATE TABLE sandbox_templates (
    id uuid PRIMARY KEY,
    namespace text NOT NULL CHECK (namespace <> ''),
    name text NOT NULL CHECK (name <> ''),
    readiness text NOT NULL CHECK (readiness IN ('ready', 'pending', 'failed', 'unknown')),
    archived_at timestamptz
);
CREATE UNIQUE INDEX active_sandbox_template_name ON sandbox_templates(namespace, name) WHERE archived_at IS NULL;
ALTER TABLE repositories ADD COLUMN sandbox_template_id uuid REFERENCES sandbox_templates(id);
CREATE INDEX repositories_sandbox_template_id ON repositories(sandbox_template_id);
