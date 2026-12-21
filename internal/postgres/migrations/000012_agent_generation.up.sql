ALTER TABLE agents ADD COLUMN generation bigint CHECK (generation >= 0);
COMMENT ON COLUMN agents.generation IS
    'Current resource metadata generation; NULL until a post-migration observation, independently of status observed_generation';
