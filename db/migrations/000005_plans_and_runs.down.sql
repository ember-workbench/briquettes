-- Discarded old history cannot be restored by rolling the schema back.
BEGIN;
ALTER TABLE activity_attempts DROP CONSTRAINT attempt_positive;
ALTER TABLE step_visits DROP CONSTRAINT step_visit_positive;
ALTER TABLE runs DROP CONSTRAINT runs_state_check;
DROP INDEX runs_plan_id;
ALTER TABLE runs DROP COLUMN plan_id, DROP COLUMN submitted_at,
    DROP COLUMN start_confirmed_at, DROP COLUMN execution_timeout_ns,
    ALTER COLUMN accepted_snapshot DROP NOT NULL;
DROP TABLE plans;
ALTER TABLE collector_executions RENAME COLUMN run_id TO job_id;
ALTER TABLE collector_executions RENAME COLUMN provider_run_id TO run_id;
ALTER TABLE execution_events RENAME COLUMN run_id TO job_id;
ALTER TABLE source_records RENAME COLUMN run_id TO job_id;
ALTER TABLE agent_sessions RENAME COLUMN run_id TO job_id;
ALTER TABLE activity_attempts RENAME COLUMN run_id TO job_id;
ALTER TABLE step_visits RENAME COLUMN run_id TO job_id;
ALTER TABLE executions RENAME COLUMN run_id TO job_id;
ALTER TABLE runs RENAME TO jobs;
COMMIT;
