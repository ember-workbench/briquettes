-- Historical Agent identities cannot be inferred from current names.
ALTER TABLE work_item_experts
    ADD COLUMN agent_id uuid NOT NULL REFERENCES agents(id);

CREATE INDEX work_item_experts_by_agent ON work_item_experts(agent_id);
