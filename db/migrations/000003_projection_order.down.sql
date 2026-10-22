ALTER TABLE activity_attempts DROP COLUMN projection_sequence;
ALTER TABLE step_visits DROP COLUMN projection_sequence;
ALTER TABLE executions DROP COLUMN projection_sequence;
ALTER TABLE jobs DROP COLUMN projection_sequence;
ALTER TABLE jobs DROP COLUMN projection_execution_id;
ALTER TABLE jobs DROP COLUMN projection_started_at;
