-- Explicit application-data reset. Keep schema/migration bookkeeping and the
-- publication counter so previously published cursors are never reused.
BEGIN;
TRUNCATE execution_events, source_processing, source_records, agent_sessions,
    activity_attempts, step_visits, temporal_collections, temporal_executions,
    executions, plans;

-- Start discovery at the reset boundary rather than recollecting discarded work.
INSERT INTO temporal_collection_state(singleton, capture_start)
VALUES (true, clock_timestamp())
ON CONFLICT (singleton) DO UPDATE SET capture_start = EXCLUDED.capture_start;
COMMIT;
