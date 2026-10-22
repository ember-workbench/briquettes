CREATE INDEX jobs_repository_state_cursor ON jobs(repository, state, recorded_cursor);
CREATE INDEX source_records_job_received ON source_records(job_id, received_at, id);
CREATE INDEX source_records_session_sequence ON source_records(session_id, source_sequence);
CREATE INDEX source_processing_pending ON source_processing(record_id) WHERE status = 'pending';
CREATE INDEX execution_events_job_cursor ON execution_events(job_id, cursor);
CREATE INDEX execution_events_session_cursor ON execution_events(session_id, cursor);
CREATE INDEX execution_events_attempt_cursor ON execution_events(attempt_id, cursor);
CREATE INDEX collector_executions_poll ON collector_executions(state, updated_at);
