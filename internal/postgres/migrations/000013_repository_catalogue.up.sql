CREATE TABLE repositories (
    id text PRIMARY KEY,
    name text NOT NULL,
    clone_url text NOT NULL,
    default_branch text NOT NULL,
    archived boolean NOT NULL,
    available boolean NOT NULL
);
