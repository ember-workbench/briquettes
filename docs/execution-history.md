# Execution history

The existing API hosts authenticated ingestion, PostgreSQL history, source
processing, Temporal collection and resumable SSE. Workers keep a durable local
outbox and send JSON batches using the generated OpenAPI client. Large content
streams over authenticated HTTP into API-owned artifact storage. Workers never
mount API artifacts. No broker is required.

## Configuration and migrations

PostgreSQL is the API service database; history is one consumer of that shared
service persistence. Compose runs `api-db` with database/owner
`briquettes_api`, a persistent `api-data` volume and an explicit `migrate`
job before API startup. Configure `DATABASE_URL` on the API and migration command.
The API owns the connection pool and validates the complete service schema before
injecting the pool into history. History repositories own their domain SQL, not
service connection configuration or schema versioning.

```sh
DATABASE_URL='postgres://briquettes_api:password@postgres/briquettes_api?sslmode=require' migrate
```

Migrations are ordered, checked-in service schema lineage. Existing migration
filenames and history-domain tables remain unchanged. They currently create
unqualified tables in PostgreSQL's `public` schema; there is no separate SQL
schema or database selected by a history setting. API startup checks compatibility
and never applies DDL. `migrate` applies service migrations explicitly;
`history-reprocess` uses the same `DATABASE_URL` when queueing reinterpretation.

API authentication is independent of PostgreSQL. `API_TOKEN` without a database
permits authenticated stateless job and artifact operations. With no token, the
API starts for public health/discovery but every protected operation returns 503.
`DATABASE_URL` alone opens and checks the service database with history disabled.
History starts only when the API has both its pool and service token. There is no
history-specific credential, enable flag or alternate database URL.

Agent workers need `HISTORY_INGEST_URL` (the API base URL) and the matching
`API_SERVICE_TOKEN`, carrying the API's `API_TOKEN` value. They have no
database credentials. Without these settings,
event history is disabled and reports fail before model launch because no content
publisher is configured. Both settings must be supplied together for every agent
backend. Claude uses HTTP report publication and process logging; it has no event
capture adapter. Local Compose uses development credentials; deployment IaC
supplies the database and shared service credential. Ingestion is
`POST /internal/history/records` with bearer authentication. All job/history/source/artifact operations and A2A require the same API bearer
credential. GET/HEAD service info, health and agent-card discovery are public.
Missing or wrong credentials return 401; an unconfigured service token returns
503 for protected routes.

Set a requested model explicitly when desired:

```sh
AGENT_MODEL=YOUR_MODEL_ID
```

Compose exposes this through `CODER_MODEL` and `REVIEWER_MODEL`. Each session
records the requested name separately from any reported model. An unset model
keeps Codex's default selection and unknown effective identity. The image sets
`CODEX_VERSION` from its installed build argument, currently `0.162.1`. Custom CLI
images must supply their actual version. Unknown or unsupported versions retain
original bytes without claiming compatible semantic interpretation. Mock usage
stays unknown. Claude capture is deferred.

## Reading history

The [OpenAPI contract](../api/openapi.yaml) and generated Go client cover:

- `GET /jobs?repository=...&status=...`: recorded jobs.
- `GET /jobs/{id}/history`: executions, visits, attempts, sessions, model
  provenance, usage and processing/collection completeness.
- `GET /jobs/{id}/events`: cursor-paged timeline. `include_raw=true` includes
  historical terminal chunks; new sessions produce semantic records and lifecycle
  facts. Session, attempt, source and event-type filters are available.
- `GET /jobs/{id}/events/stream`: SSE with `id`, `event: history` and JSON data.
  Resume strictly after `Last-Event-ID`, or `cursor` when the header is absent.
  Heartbeat comments arrive every 15 seconds. Blocked writes disconnect after
  10 seconds; viewers reconnect using the last received cursor.
- `GET /jobs/{id}/source-records/{record}`: immutable original and processing
  status. An inline body is exact original bytes encoded as base64. For an artifact
  reference, request `GET /jobs/{id}/artifacts/{artifact.id}` to stream all bytes.
  Timeline payloads above 64 KiB contain `source_record_id`; follow this source
  detail route, then its inline body or artifact reference. A reference is not
  missing output.

Publication cursors are independent of provider timestamps. Stable event IDs and
transform generations identify replacements after reprocessing. Reprocessing
replaces interpretation without rerunning agents or adding usage a second time:

```sh
docker compose exec api history-reprocess --record RECORD_ID
# Explicitly queue every original instead:
docker compose exec api history-reprocess --all
```

The collector preserves the accepted frozen workflow input and observed Git,
PR and CI activity inputs/results. It performs no new GitHub synchronization.
Collection begins at a durable enablement timestamp, including then-open
executions. Expired provider history is explicitly unavailable. Pending activity
metadata is labeled as a snapshot, not complete retry history. Worker-captured
retry attempts also appear in history with `worker_observed: true`. Their
activity state stays unknown until scheduler evidence supplies it; process exit
and answer acceptance remain session facts.

## Durability and logs

The default outbox is `/workspaces/history-outbox/{worker_id}`.
`HISTORY_OUTBOX_DIR` overrides that worker's directory;
`HISTORY_OUTBOX_CAPACITY_BYTES` defaults to 1GiB. Keep the volume across container
replacement and give each worker exclusive ownership. Records are removed only
after committed API acknowledgement. Rejected originals remain in `quarantine`
and emit an error diagnostic. Capacity includes envelopes, staged bodies and retained quarantine. The inline
cutoff is 4 MiB; larger originals are staged privately and uploaded before their
source envelope. Upload acknowledgement alone never deletes pending data. Lost
responses safely repeat stable content and source identities.

Binary uploads allow 64 MiB with a two-minute read deadline and operation timeout.
Ingestion allows 128 records, 8 MiB of decoded envelopes/inline bytes and 16 MiB
encoded JSON. Outbox envelopes allow 8 MiB. Interpretation retains its 16 MiB
bound: larger originals remain downloadable with an unsupported diagnostic.
Normalized payloads above 64 KiB reference their original. The in-house parser,
provider transforms, immutable originals, persisted normalized events, summaries,
background processing, replacement generations/reprocessing and Temporal
collection remain. Provider-neutral message/tool/usage payload schemas are a
separate follow-up before another provider adapter.

Capture must persist initial context before launching a session. Storage failures
after launch keep draining process output, mark capture incomplete and report
observed gaps when persistence recovers. A live JSONL frame can spill at most
64 MiB; an oversized frame is explicitly dropped through its next newline before
framing resumes. Finite storage does not cover an unlimited outage or volume
loss. Database/artifact retention and backups remain deployment responsibilities.
Existing terminal chunks and completed archives remain readable; new sessions
produce neither and no longer accumulate `harness.log`.

Worker receipts default to `WORKSPACE_ROOT/receipts/{worker_id}`. A worker
`ARTIFACT_DIR` override must point to private persistent storage; the API's setting
continues to identify API-owned downloaded artifacts. Accepted reports are staged
under the owning lease's `accepted-reports` directory before upload. Delivery and
completion-receipt failures recover this accepted state without a new model call.
See [storage ownership and recovery](operations/storage-and-recovery.md) for
deployment responsibilities.

Process stdout/stderr reach their matching container streams with capture enabled,
disabled or offline, including Claude. Reconstructable JSON entries contain
base64 `data`, `stream`, byte `offset` and available job/session correlation.
Each entry represents at most 16 KiB input bytes; delivery retries do not repeat
process logs. Prompt/context, original tool events and acceptance facts are
available from HTTP history. Credentials and private native configuration are
not collected.

Loki scraping/retention, Tempo/OTLP infrastructure and tracing remain deployment
work. Container emissions are tested locally; actual arrival in Loki requires
checking the deployed scraper and labels.

## Verification

Database tests use Go Testcontainers with PostgreSQL 17 and isolated schemas.
Docker is required; these tests fail rather than silently skip when it is absent.
`TEST_DATABASE_URL` optionally selects an isolated external test database.

`scripts/ci-integration.sh` builds isolated images and tests actual Temporal,
PostgreSQL, workers, API outage/recovery, stored evidence and SSE replay. It uses
mock model/GitHub boundaries and needs no external service credentials.
