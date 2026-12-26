ALTER TABLE work_items
    ADD COLUMN status_reason text,
    DROP CONSTRAINT work_items_check,
    ADD CONSTRAINT work_items_check CHECK (
        ((status = 'open' AND status_reason IS NULL) OR
         (status = 'pending' AND status_reason IS NOT DISTINCT FROM 'foreman_startup_pending') OR
         (status = 'failed' AND status_reason IS NOT DISTINCT FROM 'foreman_startup_failed'))
            AND closed_by IS NULL AND closed_at IS NULL
        OR status IN ('completed', 'canceled') AND status_reason IS NULL
            AND closed_by IS NOT NULL AND closed_at IS NOT NULL
    );
