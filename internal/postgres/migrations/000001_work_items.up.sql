CREATE TABLE actors (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    issuer text NOT NULL,
    external_id text NOT NULL CHECK (external_id <> ''),
    display_name text NOT NULL CHECK (display_name <> ''),
    UNIQUE (issuer, external_id)
);

-- Repository and team configuration are frozen when the item is reserved.
CREATE TABLE work_items (
    id text PRIMARY KEY,
    request_id text NOT NULL,
    title text NOT NULL,
    description text NOT NULL,
    repository_name text NOT NULL,
    repository_url text NOT NULL,
    base_branch text NOT NULL,
    team_key text NOT NULL,
    team_name text NOT NULL,
    status text NOT NULL,
    summary text NOT NULL DEFAULT '',
    created_by bigint NOT NULL REFERENCES actors(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    closed_by bigint REFERENCES actors(id),
    closed_at timestamptz,
    UNIQUE (created_by, request_id),
    CHECK (
        (status = 'open' AND closed_by IS NULL AND closed_at IS NULL) OR
        (status IN ('completed', 'canceled') AND closed_by IS NOT NULL AND closed_at IS NOT NULL)
    )
);

-- Each assigned expert can bind one conversation.
CREATE TABLE work_item_experts (
    work_item_id text NOT NULL REFERENCES work_items(id),
    expert_id text NOT NULL CHECK (expert_id <> ''),
    is_foreman boolean NOT NULL,
    description text NOT NULL,
    session_id text UNIQUE CHECK (session_id <> ''),
    PRIMARY KEY (work_item_id, expert_id)
);

CREATE UNIQUE INDEX work_item_foreman ON work_item_experts (work_item_id) WHERE is_foreman;

-- A template can be reserved before a sandbox is requested (NULL status).
CREATE TABLE work_item_sandboxes (
    work_item_id text PRIMARY KEY REFERENCES work_items(id),
    template_name text NOT NULL,
    status text CHECK (status IN ('preparing', 'prepared', 'deleting', 'deleted', 'error')),
    error_message text NOT NULL DEFAULT '',
    provider_id text CHECK (provider_id <> ''),
    expires_at timestamptz,
    clone_started boolean NOT NULL DEFAULT false,
    clone_process_id text CHECK (clone_process_id <> ''),
    delete_deadline timestamptz,
    CHECK (NOT clone_started OR provider_id IS NOT NULL),
    CHECK (clone_process_id IS NULL OR clone_started)
);

-- Briquettes records delivery of the first message. The provider owns execution.
CREATE TABLE delegations (
    id text PRIMARY KEY,
    work_item_id text NOT NULL,
    expert_id text NOT NULL,
    position bigint GENERATED ALWAYS AS IDENTITY,
    dispatch_status text NOT NULL CHECK (dispatch_status IN ('pending', 'failed', 'dispatch_unconfirmed', 'canceled')),
    error_message text NOT NULL DEFAULT '',
    provider_task_id text CHECK (provider_task_id <> ''),
    FOREIGN KEY (work_item_id, expert_id) REFERENCES work_item_experts(work_item_id, expert_id)
);

CREATE INDEX delegations_by_expert ON delegations (work_item_id, expert_id, position);

-- Pending messages include continuations. Order spans all experts on the item.
CREATE TABLE delegation_dispatches (
    message_id text PRIMARY KEY,
    delegation_id text NOT NULL REFERENCES delegations(id),
    position bigint GENERATED ALWAYS AS IDENTITY,
    sending boolean NOT NULL DEFAULT false
);

CREATE INDEX delegation_dispatches_by_delegation ON delegation_dispatches (delegation_id);

-- A provider may deliver the same response notification more than once.
CREATE TABLE delegation_response_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    delegation_id text NOT NULL REFERENCES delegations(id),
    event_hash bytea NOT NULL,
    payload jsonb NOT NULL,
    received_at timestamptz NOT NULL DEFAULT now(),
    processed_at timestamptz,
    UNIQUE (delegation_id, event_hash)
);
