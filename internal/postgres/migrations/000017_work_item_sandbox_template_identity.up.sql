ALTER TABLE work_item_sandboxes ADD COLUMN template_id uuid NOT NULL REFERENCES sandbox_templates(id);
