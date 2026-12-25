package postgres

const relinkAgentsToHarness = `
UPDATE agents
SET harness_id = @id
WHERE namespace = @namespace
  AND harness_name = @name
  AND archived_at IS NULL
  AND harness_id IS DISTINCT FROM @id::uuid
`

const archiveConflictingModels = `
UPDATE model_configs
SET archived_at = now()
WHERE namespace = @namespace
  AND name = @name
  AND archived_at IS NULL
  AND id IS DISTINCT FROM @id::uuid
`

const relinkTemplateModels = `
UPDATE agent_templates
SET model_config_id = @id
WHERE namespace = @namespace
  AND archived_at IS NULL
  AND model_namespace = @namespace
  AND model_name = @name
  AND external_model_kind IS NULL
  AND model_config_id IS DISTINCT FROM @id::uuid
`

const relinkHarnessModels = `
UPDATE harness_models AS hm
SET model_config_id = @id
FROM harnesses AS h
WHERE h.id = hm.harness_id
  AND h.namespace = @namespace
  AND h.archived_at IS NULL
  AND hm.model_namespace = @namespace
  AND hm.model_name = @name
  AND hm.external_model_kind IS NULL
  AND hm.model_config_id IS DISTINCT FROM @id::uuid
`

const deleteUnconfiguredHarnessModels = `
DELETE FROM harness_models
WHERE harness_id = @id
  AND purpose <> ALL(COALESCE(@purposes::text[], '{}'))
`

const upsertHarnessModel = `
INSERT INTO harness_models (
    harness_id,
    purpose,
    model_namespace,
    model_name,
    external_model_kind,
    model_config_id
) VALUES (
    @id,
    @purpose,
    @model_namespace,
    @model_name,
    NULLIF(@external_kind, ''),
    ` + resolvedModel + `
)
ON CONFLICT (harness_id, purpose) DO UPDATE
SET
    model_namespace = excluded.model_namespace,
    model_name = excluded.model_name,
    external_model_kind = excluded.external_model_kind,
    model_config_id = excluded.model_config_id
WHERE harness_models.model_namespace IS DISTINCT FROM excluded.model_namespace
   OR harness_models.model_name IS DISTINCT FROM excluded.model_name
   OR harness_models.external_model_kind IS DISTINCT FROM excluded.external_model_kind
   OR harness_models.model_config_id IS DISTINCT FROM excluded.model_config_id
`

const reconcileAgentEgressGrants = `
WITH removed AS (
    DELETE FROM agent_egress_policy
    WHERE agent_id = @agent
      AND policy_name <> ALL(@names::text[])
)
INSERT INTO agent_egress_policy (
    agent_id,
    policy_name,
    external_kind,
    egress_policy_id
)
SELECT
    @agent,
    refs.name,
    NULLIF(refs.kind, ''),
    p.id
FROM unnest(@names::text[], @kinds::text[]) AS refs(name, kind)
LEFT JOIN egress_policies AS p
  ON p.namespace = @namespace
 AND p.name = refs.name
 AND refs.kind = ''
 AND p.archived_at IS NULL
ON CONFLICT (agent_id, policy_name) DO UPDATE
SET
    external_kind = excluded.external_kind,
    egress_policy_id = excluded.egress_policy_id
WHERE agent_egress_policy.external_kind IS DISTINCT FROM excluded.external_kind
   OR agent_egress_policy.egress_policy_id IS DISTINCT FROM excluded.egress_policy_id
`

const archiveConflictingPolicies = `
UPDATE egress_policies
SET archived_at = now()
WHERE namespace = @namespace
  AND name = @name
  AND archived_at IS NULL
  AND id IS DISTINCT FROM @id::uuid
`

const relinkAgentEgressGrants = `
UPDATE agent_egress_policy AS g
SET egress_policy_id = @id
FROM agents AS a
WHERE a.id = g.agent_id
  AND a.namespace = @namespace
  AND a.archived_at IS NULL
  AND g.policy_name = @name
  AND g.external_kind IS NULL
  AND g.egress_policy_id IS DISTINCT FROM @id::uuid
`
