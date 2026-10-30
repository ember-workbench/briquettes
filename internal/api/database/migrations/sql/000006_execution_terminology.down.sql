-- Downgrade also clears format-dependent data; it does not install old readers.
-- The publication counter is preserved in both directions.
BEGIN;
TRUNCATE execution_events, source_processing, source_records, agent_sessions,
    activity_attempts, step_visits, temporal_collections, temporal_executions,
    executions, plans;

ALTER INDEX temporal_collections_poll RENAME TO collector_executions_poll;
ALTER INDEX execution_events_execution_cursor RENAME TO execution_events_job_cursor;
ALTER INDEX source_records_execution_received RENAME TO source_records_job_received;
ALTER INDEX executions_plan_id RENAME TO runs_plan_id;
ALTER INDEX executions_repository_state_cursor RENAME TO jobs_repository_state_cursor;
ALTER TABLE temporal_collection_state RENAME TO collector_state;
ALTER TABLE collector_state RENAME CONSTRAINT temporal_collection_state_singleton_check TO collector_state_singleton_check;
ALTER TABLE collector_state RENAME CONSTRAINT temporal_collection_state_pkey TO collector_state_pkey;
ALTER TABLE event_publication RENAME TO history_publication;
ALTER TABLE history_publication RENAME CONSTRAINT event_publication_singleton_check TO history_publication_singleton_check;
ALTER TABLE history_publication RENAME CONSTRAINT event_publication_pkey TO history_publication_pkey;
ALTER TABLE temporal_collections RENAME TO collector_executions;
ALTER TABLE collector_executions RENAME CONSTRAINT temporal_collections_identity_key TO collector_executions_namespace_job_id_run_id_key;
ALTER TABLE collector_executions RENAME CONSTRAINT temporal_collections_execution_id_fkey TO collector_executions_job_id_fkey;
ALTER TABLE collector_executions RENAME CONSTRAINT temporal_collections_temporal_execution_id_fkey TO collector_executions_execution_id_fkey;
ALTER TABLE collector_executions RENAME CONSTRAINT temporal_collections_pkey TO collector_executions_pkey;
ALTER TABLE collector_executions RENAME COLUMN temporal_run_id TO provider_run_id;
ALTER TABLE collector_executions RENAME COLUMN execution_id TO run_id;
ALTER TABLE collector_executions RENAME COLUMN temporal_execution_id TO execution_id;
ALTER TABLE source_records RENAME CONSTRAINT source_records_execution_id_fkey TO source_records_job_id_fkey;
ALTER TABLE source_records RENAME COLUMN execution_id TO run_id;
ALTER TABLE source_records RENAME COLUMN temporal_execution_id TO execution_id;
ALTER TABLE execution_events RENAME CONSTRAINT execution_events_execution_id_fkey TO execution_events_job_id_fkey;
ALTER TABLE execution_events RENAME COLUMN execution_id TO run_id;
ALTER TABLE agent_sessions RENAME CONSTRAINT agent_sessions_execution_id_fkey TO agent_sessions_job_id_fkey;
ALTER TABLE agent_sessions RENAME COLUMN execution_id TO run_id;
ALTER TABLE activity_attempts RENAME CONSTRAINT activity_attempts_execution_id_fkey TO activity_attempts_job_id_fkey;
ALTER TABLE activity_attempts RENAME COLUMN execution_id TO run_id;
ALTER TABLE step_visits RENAME CONSTRAINT step_visits_execution_id_fkey TO step_visits_job_id_fkey;
ALTER TABLE step_visits RENAME COLUMN execution_id TO run_id;
ALTER TABLE executions RENAME TO runs;
ALTER TABLE runs RENAME COLUMN projection_temporal_execution_id TO projection_execution_id;
ALTER TABLE runs RENAME CONSTRAINT executions_state_check TO runs_state_check;
ALTER TABLE runs RENAME CONSTRAINT executions_execution_timeout_ns_check TO runs_execution_timeout_ns_check;
ALTER TABLE runs RENAME CONSTRAINT executions_plan_id_fkey TO runs_plan_id_fkey;
ALTER TABLE runs RENAME CONSTRAINT executions_recorded_cursor_key TO jobs_recorded_cursor_key;
ALTER TABLE runs RENAME CONSTRAINT executions_pkey TO jobs_pkey;
ALTER TABLE temporal_executions RENAME TO executions;
ALTER TABLE executions RENAME CONSTRAINT temporal_executions_execution_id_fkey TO executions_job_id_fkey;
ALTER TABLE executions RENAME CONSTRAINT temporal_executions_pkey TO executions_pkey;
ALTER TABLE executions RENAME COLUMN execution_id TO run_id;

UPDATE collector_state SET capture_start=clock_timestamp() WHERE singleton;
COMMIT;
