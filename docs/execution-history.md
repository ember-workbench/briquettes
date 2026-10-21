# Execution history

The existing API hosts authenticated ingestion, PostgreSQL history, source
processing, Temporal collection and resumable SSE. Workers keep a durable local
outbox and send JSON batches using the generated OpenAPI client. Large content
uses the existing shared artifact store. No broker is required.

## Configuration and migrations

Compose includes a history database, persistent volumes and an explicit `migrate`
job that completes before API startup. For other deployments, configure
`HISTORY_DATABASE_URL` and `HISTORY_INGEST_TOKEN` on the API. Apply migrations
before starting it; API startup checks the schema and never applies DDL.

```sh
HISTORY_DATABASE_URL='postgres://factory:password@postgres/factory?sslmode=require' migrate
```

Agent workers need `HISTORY_INGEST_URL` (the API base URL) and the matching
`HISTORY_INGEST_TOKEN`. They have no database credentials. Without these settings,
history is disabled. Local Compose uses development credentials; deployment IaC
supplies the database and internal ingestion credential. Ingestion is
`POST /internal/history/records` with bearer authentication. History/control
queries retain the existing trusted-network API boundary; web login and public
exposure are outside this release.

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
  terminal chunks; session, attempt, source and event-type filters are available.
- `GET /jobs/{id}/events/stream`: SSE with `id`, `event: history` and JSON data.
  Resume strictly after `Last-Event-ID`, or `cursor` when the header is absent.
  Heartbeat comments arrive every 15 seconds. Blocked writes disconnect after
  10 seconds; viewers reconnect using the last received cursor.
- `GET /jobs/{id}/source-records/{record}`: immutable original and processing
  status. Large bodies reference the existing artifact download API.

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
and emit an error diagnostic. Capacity measures envelopes and inline content;
referenced artifacts occupy the separately shared artifact volume.

Capture must persist initial context before launching a session. Storage failures
after launch keep draining and mirroring output, mark capture incomplete and
report observed gaps when persistence recovers. Finite storage does not cover an
unlimited outage or volume loss. Database/artifact retention and backups remain
deployment responsibilities. This release does not automatically delete originals
or promise historical backfill.

Supplied prompts, instruction contents, schemas, model metadata, final responses
and acceptance outcomes reach container logs. Stdout/stderr use their matching
container streams. Content is base64 in reconstructable 16KiB parts carrying
`record_id`, session/correlation identity, `sequence` and `part`. Semantic records
reference already-mirrored stdout byte offsets. Delivery retries do not repeat
these contents. Credentials and private native configuration are not collected.

Loki scraping/retention, Tempo/OTLP infrastructure and tracing remain deployment
work. Container emissions are tested locally; actual arrival in Loki requires
checking the deployed scraper and labels.

## Verification

Database tests use Go Testcontainers with PostgreSQL 17 and isolated schemas.
Docker is required; these tests fail rather than silently skip when it is absent.
`HISTORY_TEST_DATABASE_URL` optionally selects an isolated external test database.

`scripts/ci-integration.sh` builds isolated images and tests actual Temporal,
PostgreSQL, workers, API outage/recovery, stored evidence and SSE replay. It uses
mock model/GitHub boundaries and needs no external service credentials.
