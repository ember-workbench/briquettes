ALTER TABLE agents
    ALTER COLUMN harness_id SET NOT NULL,
    DROP COLUMN harness_name;
