-- One-time breaking format cutover. Source records, frozen snapshots and
-- projections use one current execution/event contract; old records are discarded.
-- Preserve the publication counter so no committed cursor is ever reused.
BEGIN;
TRUNCATE execution_events, source_processing, source_records, agent_sessions,
    activity_attempts, step_visits, collector_executions, executions, runs, plans;

ALTER TABLE executions RENAME COLUMN run_id TO execution_id;
ALTER TABLE executions RENAME CONSTRAINT executions_pkey TO temporal_executions_pkey;
ALTER TABLE executions RENAME CONSTRAINT executions_job_id_fkey TO temporal_executions_execution_id_fkey;
ALTER TABLE executions RENAME TO temporal_executions;
ALTER TABLE runs RENAME CONSTRAINT jobs_pkey TO executions_pkey;
ALTER TABLE runs RENAME CONSTRAINT jobs_recorded_cursor_key TO executions_recorded_cursor_key;
ALTER TABLE runs RENAME CONSTRAINT runs_plan_id_fkey TO executions_plan_id_fkey;
ALTER TABLE runs RENAME CONSTRAINT runs_execution_timeout_ns_check TO executions_execution_timeout_ns_check;
ALTER TABLE runs RENAME CONSTRAINT runs_state_check TO executions_state_check;
ALTER TABLE runs RENAME COLUMN projection_execution_id TO projection_temporal_execution_id;
ALTER TABLE runs RENAME TO executions;
ALTER TABLE step_visits RENAME COLUMN run_id TO execution_id;
ALTER TABLE step_visits RENAME CONSTRAINT step_visits_job_id_fkey TO step_visits_execution_id_fkey;
ALTER TABLE activity_attempts RENAME COLUMN run_id TO execution_id;
ALTER TABLE activity_attempts RENAME CONSTRAINT activity_attempts_job_id_fkey TO activity_attempts_execution_id_fkey;
ALTER TABLE agent_sessions RENAME COLUMN run_id TO execution_id;
ALTER TABLE agent_sessions RENAME CONSTRAINT agent_sessions_job_id_fkey TO agent_sessions_execution_id_fkey;
ALTER TABLE execution_events RENAME COLUMN run_id TO execution_id;
ALTER TABLE execution_events RENAME CONSTRAINT execution_events_job_id_fkey TO execution_events_execution_id_fkey;
ALTER TABLE source_records RENAME COLUMN execution_id TO temporal_execution_id;
ALTER TABLE source_records RENAME COLUMN run_id TO execution_id;
ALTER TABLE source_records RENAME CONSTRAINT source_records_job_id_fkey TO source_records_execution_id_fkey;
ALTER TABLE collector_executions RENAME COLUMN execution_id TO temporal_execution_id;
ALTER TABLE collector_executions RENAME COLUMN run_id TO execution_id;
ALTER TABLE collector_executions RENAME COLUMN provider_run_id TO temporal_run_id;
ALTER TABLE collector_executions RENAME CONSTRAINT collector_executions_pkey TO temporal_collections_pkey;
ALTER TABLE collector_executions RENAME CONSTRAINT collector_executions_execution_id_fkey TO temporal_collections_temporal_execution_id_fkey;
ALTER TABLE collector_executions RENAME CONSTRAINT collector_executions_job_id_fkey TO temporal_collections_execution_id_fkey;
ALTER TABLE collector_executions RENAME CONSTRAINT collector_executions_namespace_job_id_run_id_key TO temporal_collections_identity_key;
ALTER TABLE collector_executions RENAME TO temporal_collections;
ALTER TABLE history_publication RENAME CONSTRAINT history_publication_pkey TO event_publication_pkey;
ALTER TABLE history_publication RENAME CONSTRAINT history_publication_singleton_check TO event_publication_singleton_check;
ALTER TABLE history_publication RENAME TO event_publication;
ALTER TABLE collector_state RENAME CONSTRAINT collector_state_pkey TO temporal_collection_state_pkey;
ALTER TABLE collector_state RENAME CONSTRAINT collector_state_singleton_check TO temporal_collection_state_singleton_check;
ALTER TABLE collector_state RENAME TO temporal_collection_state;
ALTER INDEX jobs_repository_state_cursor RENAME TO executions_repository_state_cursor;
ALTER INDEX runs_plan_id RENAME TO executions_plan_id;
ALTER INDEX source_records_job_received RENAME TO source_records_execution_received;
ALTER INDEX execution_events_job_cursor RENAME TO execution_events_execution_cursor;
ALTER INDEX collector_executions_poll RENAME TO temporal_collections_poll;

UPDATE temporal_collection_state SET capture_start=clock_timestamp() WHERE singleton;
COMMIT;
