# Execution events

Events describe execution, activity and agent-session observations. The API owns
event persistence under `internal/api/repositories/events`; `internal/events` owns ingestion,
interpretation and event queries, with Temporal collection in its `temporal`
adapter. Workers and the orchestrator do not connect to the application database.
The API application service composes execution detail from these observations.
Execution submission and detail reads use `repositories/executions`. Database
connection infrastructure and migrations stay in `internal/api/database`.

Each repository uses the pool constructed and closed by the executable root. Event
publication updates its selected generation, normalized events and projections in
one transaction. Collection commits retain originals and advance their checkpoint
in one transaction. Both repositories allocate positions through the same locked
publication counter, preserving commit order. Publication identity/correlation
normalization belongs to `internal/events`, independently of SQL.

## Configuration and migrations

`DATABASE_URL` is required by the API. It selects the shared PostgreSQL database
for plans, executions, source records and projections. API startup checks the
schema; it never applies migrations. An already-applied migration 6 is not repeated
on startup or by a normal migration check. Rolling down and applying it again
would repeat its documented destructive cutover. Apply checked-in migrations explicitly with
the `migrate` command before starting the API. Compose supplies an explicit
migration job and persistent `api-data` volume.

Migration **000006 is a breaking format cutover**. Stop old producers and start
workers with empty outboxes before applying it. It clears plans, application
executions, collected Temporal executions, source records, normalized events and
projections. The publication counter is preserved so published cursors are not
reused. Its down migration also clears format-dependent data. Existing migrations
remain immutable; there are no old-record readers or compatibility aliases.

Migration **000007 performs the additional requested data reset**. It truncates
plans, application/Temporal executions, visits, attempts, sessions, source records,
processing state, normalized events and collection checkpoints. It preserves the
publication counter and resets Temporal discovery to the reset time. Existing
migrations are unchanged. Its down migration changes only migration bookkeeping:
it cannot recover deleted rows and preserves data created after the reset.

The API now requires migration version 7. Apply it through the explicit `migrate`
command while producers are stopped and old outboxes are empty. An applied
migration is not repeated on normal startup. This migration does not clear
Temporal's own persistence, worker workspace volumes or API artifact files.

`API_TOKEN` protects ingestion, cancellation, A2A and artifact publication. Workers
use `API_SERVICE_URL` and `API_SERVICE_TOKEN`; the token must match `API_TOKEN`.
Workers have no database credentials. With no configured API token, public
submission/read routes and the dashboard remain available, protected operations
return 503, and API event collection is disabled. A worker needs both service
settings for capture and report publication. Report execution fails before model
launch if its content publisher is absent.

Execution lists, detail, events, original source records and artifact downloads
are public reads. Anyone who can reach these routes can inspect prompts, output
and artifacts. Unknown or wrong credentials return 401 on protected routes.

## Identity and contracts

`execution_id` identifies the application execution. A collected Temporal instance
has a separate `temporal_execution_id`; raw SDK identity stays under `temporal`,
including `temporal.run_id`. Source envelopes use version 2. Final workflow results
contain `visits`. These identities are explicit across process boundaries.

Concrete steps register activity phase metadata and completion validation. The
Temporal adapter uses that metadata rather than a list of known step types.
Accepting an agent response does not complete a code-producing step: commit and
push must succeed. Report completion requires publication; CI and PR completion
use their own validated result contracts. Final workflow results are authoritative
for completed visits; intermediate activity results remain observations.

## Reading events

The [OpenAPI contract](../api/openapi.yaml) defines these routes and generates the
Go client and server wire types:

- `GET /api/repositories` and `GET /api/repositories/{id}/workflows`: configured
  catalog entries, including repositories without executions.
- `GET /api/executions`: saved application executions, with repository/status filters.
- `GET /api/executions/{id}`: saved execution with current Temporal status when available.
- `GET /api/executions/{id}/detail`: application execution, Temporal executions,
  ordered visits, attempts, sessions and processing/collection completeness.
- `GET /api/executions/{id}/events`: cursor-paged events with optional session,
  attempt, source and event-type filters.
- `GET /api/executions/{id}/events/stream`: SSE with publication cursor `id`,
  `event: events` and JSON data. Resume strictly after `Last-Event-ID`, or `cursor`
  when the header is absent. SSE delivers events; the dashboard separately refreshes status.
- `GET /api/executions/{id}/source-records/{record}`: immutable original bytes or an
  artifact reference, together with processing state.
- `GET /api/executions/{id}/artifacts/{artifact}`: streamed original/report bytes.

Publication cursors describe feed order. They do not determine the chronology of
visits; see [ordering](history-ordering.md). Retained source bytes support later
reinterpretation without pretending that an unsupported native format was decoded.
Requested model identity and observed model identity are recorded separately.
Unknown usage or model information remains unknown.

## Durability and recovery

Worker capture writes originals to a durable private outbox before delivery.
An entry stays pending until an exact source-record receipt is obtained, including
after a lost upload response. Retain complete bundles and their bodies together;
corrupt/rejected entries remain attributable in quarantine. Cleanup can retry
without blocking healthy delivery. Pending bytes remain subject to the outbox quota.

Each invocation uses a fresh native agent session. Step-owned accepted responses
and publication receipts allow retries to recover without another successful
model invocation. Workspace storage, fencing and API artifact backups remain
explicit deployment responsibilities. Container stdout/stderr logging works
independently of event capture; local tests do not establish deployed log retention
or hardware power-loss guarantees.

`events-reprocess --record <id>` queues one retained source for reinterpretation;
`events-reprocess --all` queues all. This explicit maintenance command uses the
API database configuration and schema checks. It does not create new originals.
See [storage and recovery](operations/storage-and-recovery.md) for backup boundaries.
