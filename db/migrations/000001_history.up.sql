CREATE TABLE history_publication (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    value bigint NOT NULL DEFAULT 0
);
INSERT INTO history_publication(singleton) VALUES (true);

CREATE TABLE jobs (
    id text PRIMARY KEY,
    repository text NOT NULL DEFAULT '',
    workflow text NOT NULL DEFAULT '',
    state text NOT NULL DEFAULT 'unknown',
    recorded_cursor bigint NOT NULL UNIQUE,
    accepted_snapshot jsonb
);
CREATE TABLE executions (
    id text PRIMARY KEY,
    job_id text NOT NULL REFERENCES jobs(id),
    body jsonb NOT NULL
);
CREATE TABLE step_visits (
    id text PRIMARY KEY,
    job_id text NOT NULL REFERENCES jobs(id),
    body jsonb NOT NULL
);
CREATE TABLE activity_attempts (
    id text PRIMARY KEY,
    job_id text NOT NULL REFERENCES jobs(id),
    body jsonb NOT NULL
);
CREATE TABLE agent_sessions (
    id text PRIMARY KEY,
    job_id text NOT NULL REFERENCES jobs(id),
    body jsonb NOT NULL
);

CREATE TABLE source_records (
    id text PRIMARY KEY,
    job_id text NOT NULL REFERENCES jobs(id),
    execution_id text NOT NULL DEFAULT '',
    attempt_id text NOT NULL DEFAULT '',
    session_id text NOT NULL DEFAULT '',
    source text NOT NULL,
    source_sequence bigint NOT NULL CHECK (source_sequence > 0),
    captured_at timestamptz NOT NULL,
    received_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    envelope jsonb NOT NULL,
    body bytea,
    content_digest bytea NOT NULL
);
CREATE TABLE source_processing (
    record_id text PRIMARY KEY REFERENCES source_records(id),
    status text NOT NULL DEFAULT 'pending',
    transform_version integer NOT NULL DEFAULT 0,
    generation integer NOT NULL DEFAULT 0,
    selected_generation integer NOT NULL DEFAULT 0,
    diagnostic text NOT NULL DEFAULT ''
);
CREATE TABLE execution_events (
    cursor bigint PRIMARY KEY,
    record_id text NOT NULL REFERENCES source_records(id),
    generation integer NOT NULL,
    ordinal integer NOT NULL,
    job_id text NOT NULL REFERENCES jobs(id),
    session_id text NOT NULL DEFAULT '',
    attempt_id text NOT NULL DEFAULT '',
    source text NOT NULL,
    event_type text NOT NULL,
    raw_output boolean NOT NULL DEFAULT false,
    body jsonb NOT NULL,
    UNIQUE (record_id, generation, ordinal)
);

CREATE TABLE collector_state (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    capture_start timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE collector_executions (
    execution_id text PRIMARY KEY REFERENCES executions(id),
    job_id text NOT NULL REFERENCES jobs(id),
    namespace text NOT NULL,
    run_id text NOT NULL,
    state text NOT NULL DEFAULT 'running',
    last_event_id bigint NOT NULL DEFAULT 0,
    next_page bytea,
    collection_error text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (namespace, job_id, run_id)
);
