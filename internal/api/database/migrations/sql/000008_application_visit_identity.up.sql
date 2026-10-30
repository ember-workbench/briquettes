-- Persist application visit identity independently from engine observations.
BEGIN;

-- Identity components are validated ASCII IDs. Assemble compact JSON strings
-- explicitly so formatting matches encoding/json without whitespace differences.
CREATE FUNCTION pg_temp.application_visit_id(execution_id text, scope text, step_id text, visit integer)
RETURNS text LANGUAGE sql IMMUTABLE STRICT AS $$
 SELECT encode(sha256(convert_to('["application-visit-v1",' ||
 to_json(execution_id)::text || ',' || to_json(scope)::text || ',' ||
 to_json(step_id)::text || ',' || to_json(visit::text)::text || ']', 'UTF8')), 'hex')
$$;

ALTER TABLE step_visits
 ADD COLUMN temporal_execution_id text,
 ADD COLUMN step_id text,
 ADD COLUMN visit_number integer;
UPDATE step_visits SET
 temporal_execution_id=coalesce(body->>'temporal_execution_id',''),
 step_id=body->>'step_id',
 visit_number=(body->>'visit')::integer;
UPDATE step_visits SET
 id=pg_temp.application_visit_id(execution_id,temporal_execution_id,step_id,visit_number),
 body=jsonb_set(body,'{id}',to_jsonb(pg_temp.application_visit_id(execution_id,temporal_execution_id,step_id,visit_number)));
ALTER TABLE step_visits
 ALTER COLUMN temporal_execution_id SET NOT NULL,
 ALTER COLUMN step_id SET NOT NULL,
 ALTER COLUMN visit_number SET NOT NULL,
 ADD CONSTRAINT step_visits_identity_key UNIQUE(execution_id,temporal_execution_id,step_id,visit_number),
 ADD CONSTRAINT step_visits_number_positive CHECK(visit_number>0),
 ADD CONSTRAINT step_visits_step_nonempty CHECK(step_id<>'');

-- Records may arrive before their engine visit projection. Materialize their
-- application visit now so all four correlations can reference a durable row.
WITH candidates AS (
 SELECT execution_id, temporal_execution_id, envelope AS body, 1 AS priority FROM source_records
 UNION ALL
 SELECT e.execution_id, coalesce(e.body->>'temporal_execution_id',r.temporal_execution_id,''),
        r.envelope || e.body, 2 FROM execution_events e JOIN source_records r ON r.id=e.record_id
 UNION ALL
 SELECT execution_id, coalesce(body->>'temporal_execution_id',''),body,3 FROM activity_attempts
 UNION ALL
 SELECT execution_id, coalesce(body->>'temporal_execution_id',''),body,4 FROM agent_sessions
), correlated AS (
 SELECT execution_id,temporal_execution_id,body,priority,body->>'step_id' AS step_id,
        (body->>'visit')::integer AS visit_number
 FROM candidates WHERE coalesce(body->>'step_id','')<>'' AND coalesce(body->>'visit','0')::integer>0
), selected AS (
 SELECT DISTINCT ON(execution_id,temporal_execution_id,step_id,visit_number) *,
 max(nullif(body->>'worker_id','')) OVER identity AS worker_id,
 max(nullif(body->>'worker_revision','')) OVER identity AS worker_revision,
 max(nullif(body->>'operation','')) OVER identity AS operation
 FROM correlated WINDOW identity AS (PARTITION BY execution_id,temporal_execution_id,step_id,visit_number) ORDER BY execution_id,temporal_execution_id,step_id,visit_number,priority
)
INSERT INTO step_visits(id,execution_id,temporal_execution_id,step_id,visit_number,body)
SELECT pg_temp.application_visit_id(execution_id,temporal_execution_id,step_id,visit_number),
 execution_id,temporal_execution_id,step_id,visit_number,
 jsonb_build_object('id',pg_temp.application_visit_id(execution_id,temporal_execution_id,step_id,visit_number),
 'temporal_execution_id',temporal_execution_id,'step_id',step_id,'visit',visit_number,
 'worker_id',coalesce(worker_id,''),'worker_revision',coalesce(worker_revision,''),
 'operation',coalesce(operation,''),'state','unknown')
FROM selected ON CONFLICT(execution_id,temporal_execution_id,step_id,visit_number) DO NOTHING;

ALTER TABLE source_records ADD COLUMN visit_id text REFERENCES step_visits(id);
ALTER TABLE execution_events ADD COLUMN visit_id text REFERENCES step_visits(id);
ALTER TABLE activity_attempts ADD COLUMN visit_id text REFERENCES step_visits(id);
ALTER TABLE agent_sessions ADD COLUMN visit_id text REFERENCES step_visits(id);
UPDATE source_records r SET visit_id=v.id FROM step_visits v
 WHERE v.execution_id=r.execution_id AND v.temporal_execution_id=r.temporal_execution_id
 AND v.step_id=r.envelope->>'step_id' AND v.visit_number=(r.envelope->>'visit')::integer;
UPDATE execution_events e SET visit_id=v.id,body=jsonb_set(e.body,'{visit_id}',to_jsonb(v.id))
 FROM step_visits v, source_records r
 WHERE r.id=e.record_id AND v.execution_id=e.execution_id
 AND v.temporal_execution_id=coalesce(e.body->>'temporal_execution_id',r.temporal_execution_id,'')
 AND v.step_id=coalesce(e.body->>'step_id',r.envelope->>'step_id')
 AND v.visit_number=coalesce(e.body->>'visit',r.envelope->>'visit')::integer;
UPDATE activity_attempts a SET visit_id=v.id,body=jsonb_set(a.body,'{visit_id}',to_jsonb(v.id))
 FROM step_visits v WHERE v.execution_id=a.execution_id
 AND v.temporal_execution_id=coalesce(a.body->>'temporal_execution_id','')
 AND v.step_id=a.body->>'step_id' AND v.visit_number=(a.body->>'visit')::integer;
UPDATE agent_sessions s SET visit_id=v.id,body=jsonb_set(s.body,'{visit_id}',to_jsonb(v.id))
 FROM step_visits v WHERE v.execution_id=s.execution_id
 AND v.temporal_execution_id=coalesce(s.body->>'temporal_execution_id','')
 AND v.step_id=s.body->>'step_id' AND v.visit_number=(s.body->>'visit')::integer;

DROP FUNCTION pg_temp.application_visit_id(text,text,text,integer);
COMMIT;
