ALTER TABLE work_items
    DROP CONSTRAINT work_items_check,
    DROP COLUMN status_reason,
    ADD CONSTRAINT work_items_check CHECK (
        (status = 'open' AND closed_by IS NULL AND closed_at IS NULL) OR
        (status IN ('completed', 'canceled') AND closed_by IS NOT NULL AND closed_at IS NOT NULL)
    );
