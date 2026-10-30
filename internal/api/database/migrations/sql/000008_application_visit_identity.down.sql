BEGIN;
ALTER TABLE source_records DROP COLUMN visit_id;
ALTER TABLE execution_events DROP COLUMN visit_id;
ALTER TABLE activity_attempts DROP COLUMN visit_id;
ALTER TABLE agent_sessions DROP COLUMN visit_id;
UPDATE execution_events SET body=body-'visit_id';
UPDATE activity_attempts SET body=body-'visit_id';
UPDATE agent_sessions SET body=body-'visit_id';
UPDATE step_visits SET id=temporal_execution_id||':'||step_id||':'||visit_number::text,body=body-'id';
ALTER TABLE step_visits
 DROP CONSTRAINT step_visits_identity_key,
 DROP CONSTRAINT step_visits_number_positive,
 DROP CONSTRAINT step_visits_step_nonempty,
 DROP COLUMN temporal_execution_id,
 DROP COLUMN step_id,
 DROP COLUMN visit_number;
COMMIT;
