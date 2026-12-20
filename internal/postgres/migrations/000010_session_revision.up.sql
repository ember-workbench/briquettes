ALTER TABLE work_item_experts
    ADD COLUMN prepared_revision text,
    ADD CONSTRAINT session_revision_pair CHECK (
        (session_id IS NULL AND prepared_revision IS NULL)
        OR (
            session_id IS NOT NULL
            AND prepared_revision IS NOT NULL
            AND btrim(prepared_revision) <> ''
        )
    );
