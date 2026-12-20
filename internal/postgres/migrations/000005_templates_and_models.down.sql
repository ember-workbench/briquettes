ALTER TABLE agents
    DROP COLUMN agent_template_id,
    DROP COLUMN agent_template_name;
DROP TABLE agent_templates;
DROP TABLE harness_models;
DROP TABLE model_configs;
