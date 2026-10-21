ALTER TABLE jobs ADD COLUMN projection_started_at timestamptz;
ALTER TABLE jobs ADD COLUMN projection_execution_id text NOT NULL DEFAULT '';
ALTER TABLE jobs ADD COLUMN projection_sequence bigint NOT NULL DEFAULT 0;
ALTER TABLE executions ADD COLUMN projection_sequence bigint NOT NULL DEFAULT 0;
ALTER TABLE step_visits ADD COLUMN projection_sequence bigint NOT NULL DEFAULT 0;
ALTER TABLE activity_attempts ADD COLUMN projection_sequence bigint NOT NULL DEFAULT 0;
