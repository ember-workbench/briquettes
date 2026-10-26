-- Deliberate one-time reset for the breaking normalized agent payload contract.
-- Deploy with old collectors/processors stopped and worker outboxes drained.
BEGIN;
TRUNCATE execution_events, source_processing, source_records, agent_sessions,
    activity_attempts, step_visits, collector_executions, executions, jobs;
INSERT INTO collector_state(singleton, capture_start)
VALUES (true, clock_timestamp())
ON CONFLICT (singleton) DO UPDATE SET capture_start = EXCLUDED.capture_start;
-- Preserve history_publication: published cursors must never be reused.
COMMIT;
