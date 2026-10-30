-- Breaking application-data boundary: old runs have no saved plans.
BEGIN;
TRUNCATE execution_events, source_processing, source_records, agent_sessions,
    activity_attempts, step_visits, collector_executions, executions, jobs;

ALTER TABLE jobs RENAME TO runs;
ALTER TABLE collector_executions RENAME COLUMN run_id TO provider_run_id;
ALTER TABLE executions RENAME COLUMN job_id TO run_id;
ALTER TABLE step_visits RENAME COLUMN job_id TO run_id;
ALTER TABLE activity_attempts RENAME COLUMN job_id TO run_id;
ALTER TABLE agent_sessions RENAME COLUMN job_id TO run_id;
ALTER TABLE source_records RENAME COLUMN job_id TO run_id;
ALTER TABLE execution_events RENAME COLUMN job_id TO run_id;
ALTER TABLE collector_executions RENAME COLUMN job_id TO run_id;

CREATE TABLE plans (
    id text PRIMARY KEY CHECK (id <> ''),
    repository text NOT NULL CHECK (repository <> ''),
    workflow text NOT NULL CHECK (workflow <> ''),
    inputs jsonb NOT NULL CHECK (jsonb_typeof(inputs) = 'object'),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
ALTER TABLE runs
    ADD COLUMN plan_id text NOT NULL REFERENCES plans(id),
    ADD COLUMN submitted_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    ADD COLUMN start_confirmed_at timestamptz,
    ADD COLUMN execution_timeout_ns bigint NOT NULL CHECK (execution_timeout_ns > 0),
    ALTER COLUMN accepted_snapshot SET NOT NULL,
    ADD CONSTRAINT runs_state_check CHECK (state IN
      ('unknown','queued','running','completed','failed','canceled','timed_out','terminated'));
CREATE INDEX runs_plan_id ON runs(plan_id);
ALTER TABLE step_visits ADD CONSTRAINT step_visit_positive
    CHECK ((body->>'visit')::integer > 0);
ALTER TABLE activity_attempts ADD CONSTRAINT attempt_positive
    CHECK ((body->>'attempt')::integer > 0);

-- Do not reuse published cursors or reset migration bookkeeping.
INSERT INTO collector_state(singleton, capture_start)
VALUES (true, clock_timestamp())
ON CONFLICT (singleton) DO UPDATE SET capture_start = EXCLUDED.capture_start;
COMMIT;
