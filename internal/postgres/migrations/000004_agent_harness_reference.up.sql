ALTER TABLE agents ADD COLUMN harness_name text;

UPDATE agents AS a
SET harness_name = h.name
FROM harnesses AS h
WHERE a.harness_id = h.id;

ALTER TABLE agents
    ALTER COLUMN harness_name SET NOT NULL,
    ADD CHECK (harness_name <> ''),
    ALTER COLUMN harness_id DROP NOT NULL;

CREATE INDEX active_agents_by_harness_name
    ON agents(namespace, harness_name)
    WHERE archived_at IS NULL;
