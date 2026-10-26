-- The history reset is irreversible. Rolling back the schema version cannot
-- restore discarded records; this down migration intentionally changes no data.
SELECT 1;
