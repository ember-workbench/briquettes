CREATE TABLE agent_teams (
    id uuid PRIMARY KEY,
    name text NOT NULL UNIQUE CHECK (name <> ''),
    description text NOT NULL,
    foreman_id uuid NOT NULL REFERENCES agents(id),
    expert_ids uuid[] NOT NULL,
    archived boolean NOT NULL DEFAULT false,
    version bigint NOT NULL DEFAULT 1
);
ALTER TABLE repositories ADD COLUMN team_id uuid REFERENCES agent_teams(id);
ALTER TABLE repositories ADD COLUMN assignment_version bigint NOT NULL DEFAULT 1;
CREATE INDEX repositories_team_id ON repositories (team_id);
