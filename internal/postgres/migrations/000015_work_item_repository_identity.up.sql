TRUNCATE delegation_response_events, delegation_dispatches, delegations,
    work_item_sandboxes, work_item_experts, work_items;
ALTER TABLE work_items ADD COLUMN repository_id text NOT NULL;
