# Execution History Implementation Plan

> Historical implementation plan. Shared API connection/authentication settings
> have since changed; use the current [README](../../../README.md) for configuration.

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Durably capture Codex and scheduler evidence centrally and expose
original records, inspectable history, usage and resumable live events.

**Architecture:** Existing API hosts authenticated ingestion, PostgreSQL-backed
processing, history reads/SSE, and a Temporal history collector. Workers retain
records in a durable bounded outbox, post with the generated client, and mirror
captured contents to container logs independently of delivery. Domain records
remain independent of HTTP and Temporal types.

**Tech Stack:** Existing generated OpenAPI/net/http stack; pgx v5.11.0;
golang-migrate/migrate/v4 v4.20.1; PostgreSQL 17; pinned Codex 0.162.1.

**Spec:** `docs/superpowers/specs/2026-10-20-execution-history-design.md`.

## Global Constraints

- Keep work in this checkout on `feat/execution-history`; semantic commits.
- Follow AGENTS.md. Extend the authored contract before handler/client code.
- Preserve current REST/A2A, workspace/receipt identities and Claude execution.
- Capture Codex and representative mock records; no UI, auth/login system,
  GitHub synchronization, OTLP infrastructure, agent messaging or step restart.
- Workers have no DB credentials; ingestion uses a deployment bearer credential.
- Original bodies are immutable byte-preserving inline base64 or artifact refs.
- Defaults: output chunks 16 KiB; inline body 256 KiB; semantic parsing 16 MiB;
  batch 128 records/4 MiB decoded bodies; HTTP body 8 MiB.
- Outbox 1 GiB, configurable; flush 250 ms; delivery timeout 10 seconds; retry
  exponential 1–30 seconds. Fsync records and directory before eligibility.
- Processing/tailing idle poll 250 ms; SSE heartbeat 15 seconds; pages default
  100/max 500; discovery every 30 seconds/max 16 concurrent history requests.
- Acknowledge after original records and artifact references commit durably.
- Separate source processing status/version/generation from original records.
- Serialize publication cursor allocation and commit using a locked DB row;
  never expose a sequence value which can commit behind an already-read cursor.
- Preserve cancellation through I/O; independent cleanup has explicit deadlines.
- History is opt-in for existing deployments; schema changes are explicit SQL
  migrations, with startup compatibility validation and no automatic DDL.

## Review Focus

- A lost acknowledgement after commit must resend identically without duplicates;
  conflicting IDs must roll back the entire batch (Tasks 2, 5).
- A later timestamp or faster transaction must not hide an event behind a cursor;
  reprocessing replaces visible events and usage rather than doubling them
  (Tasks 2, 3, 8).
- Binary/no-newline output and records beyond semantic limits remain recoverable
  and reach logs without unbounded framing buffers (Tasks 5, 6).
- Capture failure after launch must not retry successful model work; explicit
  degradation survives sender recovery (Tasks 5, 6).
- Delayed scheduler visibility, shutdown during stream/capture, and reconnecting
  readers must retain evidence and release resources (Tasks 7–9).

## File and module ownership

- `api/openapi.yaml`, generated `pkg/factoryapi`: ingestion/history wire contract.
- `internal/history`: domain envelopes/IDs, ingestion/processing/query services,
  worker/Codex transforms and summary reduction. No HTTP/SDK imports.
- `internal/history/postgres`: SQL, transactions, projections and checkpoints.
- `db/migrations`, `internal/migrations`, `cmd/migrate`: ordered SQL and explicit
  migration lifecycle using Findur's library conventions.
- `internal/capture`: outbox, sender and session capture/log mirroring.
- `internal/harness`: Codex stdout/stderr framing and process observations.
- `internal/schedulerhistory`: Temporal discovery, import and scheduler transform.
- `internal/api/history.go`, `history_wire.go`, `history_stream.go`: generated
  strict transport adapters, auth, conversions and SSE serialization.
- `cmd/api`, `cmd/worker`: dependency construction/background lifecycle only.
- `tests/history`, `tests/integration`, Compose/CI: real PostgreSQL and factory
  capture/recovery probes without model credentials.

## Task 1: Contract for ingestion and history

**Files:** modify `api/openapi.yaml`, `pkg/factoryapi/spec_test.go`, generated
`pkg/factoryapi/api.gen.go`; create `internal/api/history.go` disabled adapters.

**Interfaces:** Add generated operations `IngestHistoryRecords`, `ListJobs`,
`GetJobHistory`, `GetJobEvents`, `StreamJobEvents`, `GetSourceRecord` at the exact
routes in the spec. Batch envelope fields: id, source, format, format_version,
job_id, execution_id, attempt_id/session_id/step_id/visit/worker fields where
known, captured_at, sequence, stream, trace_id/span_id, provider reference,
body (inline base64 or artifact reference, decoded byte size).

Domain-neutral normalized events expose string publication cursor, source-record
ID, correlation, event type, occurred/received time, JSON payload and raw-output
flag. Page cursors/SSE IDs are decimal strings; resume is strictly after cursor.
Source responses include original envelope and processing state/diagnostic.
History includes accepted job, executions, visits, attempts, sessions/model/usage
and completeness. Define models in the schema, not generic object-only responses.

- [ ] Add contract tests asserting the six added operation IDs, bearer security
  on ingestion, inline/artifact alternatives, SSE text/event-stream framing,
  string cursors, bounds, and raw JSON numeric preservation. Run before generation
  and observe missing operations/types.
- [ ] Author schemas/routes then regenerate. Add strict adapter methods returning
  declared 503 while history is absent; preserve existing routes. Existing
  `GET /jobs` is newly available only when history is configured.
- [ ] Run `go test ./pkg/factoryapi ./internal/api ./cmd/submit` and regenerate
  again with no diff. Commit `feat(api): define execution history contract`.

## Task 2: Domain identities, PostgreSQL storage and migrations

**Files:** create `internal/history/{record,identity,limits}.go`,
`internal/history/postgres/{repository,ingest,queries,checkpoints}.go`,
`db/migrations/000001_history.{up,down}.sql`, `internal/migrations`, `cmd/migrate`,
and real-DB tests in `internal/history/postgres`.

**Interfaces:** Domain `Record`, `Body`, `ProviderReference`, `Event`, `Job`,
`Execution`, `Session`, `Usage`, `Processing` own JSON-compatible values but no
generated aliases. `ExecutionID(namespace, jobID, runID) string` and
`AttemptID(namespace, jobID, runID, activityID string, attempt int) string` hash
versioned, length-safe tuples. `Repository.Ingest(ctx, []Record) error` atomically
inserts originals/pending states, creates provisional identities, and compares
canonical envelope+body digests for idempotency. `Repository.CheckSchema(ctx)`
requires version 1/clean state. `migrations.Run(ctx, sourceURL, databaseURL,
direction string) error` supports explicit up/down-one with errors preserved.

Tables: jobs/executions; step_visits/activity_attempts/agent_sessions;
source_records/source_processing/execution_events; publication counter and
collector state/checkpoints. Unique source ID and execution/history-event keys.
Raw bytes use bytea, event payloads and snapshots use jsonb. History relations
can start provisionally and later receive accepted scheduler snapshots.

- [ ] Test stable distinct tuple IDs; rejected invalid envelopes; fresh migration,
  down/up and data-preserving migration re-run; missing/dirty schema; atomic
  duplicate/conflict batches; rollback; byte-for-byte non-UTF8 source preservation.
  Test cancellation before commit. Run tests against dedicated PostgreSQL.
- [ ] Implement pinned dependencies and repositories. Match Findur migration
  error normalization, lock behavior and explicit resource closure; embed SQL
  for production command rather than depending on checkout paths.
- [ ] Exercise concurrent publication transactions: an uncommitted earlier writer
  blocks later publication; cursor pages see every committed event exactly once.
- [ ] Run real DB tests and `go test ./...`; commit `feat(history): persist source
  records with versioned PostgreSQL migrations`.

## Task 3: Central transforms and versioned projections

**Files:** create `internal/history/{service,processor,worker_transform,
codex_transform,summary}.go` and focused tests/fixtures; extend repository.

**Interfaces:** `Transformer.Transform(ctx, Record, []byte) (TransformResult,error)`
returns zero/many domain events and projection changes. Service resolves bodies
through an artifact reader, bounds semantic parsing, validates ingestion, and
owns processing/query behavior. Repository `Pending`, `Publish`, `Reprocess`
methods own transactions. Publish writes a replacement generation and atomically
selects it with projection updates. Failed/unsupported states retain originals.
Worker records normalize supplied context, session, process exit and response
acceptance independently. Codex transform normalizes known lifecycle/item/usage
events and retains unknown types without inventing tool data.

- [ ] Pin fixtures from the Docker Codex 0.162.1 protocol, verifying message,
  command/result, file change, MCP tool, usage/error, unknown/malformed and huge
  records. Run failing transform tests before implementation. Validate fixtures
  against the pinned package/source, not installed CLI 0.163.0.
- [ ] Test a source producing multiple events; processing independent of ingest;
  reprocessing replaces visible generation and session usage once. Usage reducer
  uses latest authoritative totals per report scope and preserves unknown values,
  model provenance/default policy and requested/reported disagreement.
- [ ] Implement bounded artifact loading, source-version dispatch and explicit
  diagnostics. Process pending records without blocking raw ingest/status/cancel.
- [ ] Run transform and real-DB projection tests; commit `feat(history): normalize
  worker and Codex source records`.

## Task 4: Authenticated ingestion and opt-in API composition

**Files:** modify `internal/api/{history,history_wire,validation}.go`,
`cmd/api/main.go`; create history configuration and transport tests.

**Interfaces:** Config carries concrete history service and bearer credential.
Generated ingestion operation maps wire envelopes to domain records, validates
runtime schemas and limits, verifies referenced artifacts, returns committed IDs.
`HISTORY_DATABASE_URL` enables history; `HISTORY_INGEST_TOKEN` is required then.
Missing/mismatched schema fails startup clearly; unconfigured history returns503.

- [ ] Generated client/server tests prove 401 absent/wrong credential, 413 over
  HTTP/body/batch limits, 400 invalid envelope, 409 conflicting delivery, 503 DB
  failure, no partial ack, and byte-preserving original retrieval after commit.
- [ ] Implement constant-time token check, bounded body handling, explicit wire
  converters and service calls. API must never log received source contents.
- [ ] Start/join processor under API lifecycle; close pool after handlers and
  background workers finish. Keep existing endpoints independent of DB outages.
- [ ] Run contract/race/DB tests; commit `feat(api): ingest durable history batches`.

## Task 5: Durable worker outbox and generated-client sender

**Files:** create `internal/capture/{outbox,sender,config}.go` and tests.

**Interfaces:** `OpenOutbox(dir string, capacity int64) (*Outbox,error)`,
`Append(ctx, history.Record) error`, `Pending(ctx, maxRecords,maxBytes int)`;
`Ack(ctx, ids)` deletes only committed acknowledgements. Sender uses generated
ingestion operations with 10-second timeout and bounded errors. Files are atomic
fsynced records under persistent worker storage, outside repo/session directories.

- [ ] Test restart replay, stable record IDs/sequences, duplicate ack loss,
  mid-write/temp-file recovery, full/unwritable disk, cancellation, and bounded
  batches. An HTTP fake returns outage, success and permanent single-record
  rejection; quarantine the bad record without blocking other sessions.
- [ ] Implement capped retry, split/retry permanent batch failures to isolate bad
  records, 250ms flushing and cancellation-aware waits. Do not delete on partial
  acknowledgements or transient failure. Report capacity/degraded state.
- [ ] Run filesystem/HTTP/race tests; commit `feat(capture): queue worker records
  durably and deliver through generated client`.

## Task 6: Codex/mock capture, full log mirroring and acceptance evidence

**Files:** create `internal/capture/{session,mirror,framer}.go`; modify
`internal/harness/{briquettes,codex,mock}.go`, `internal/agent/{activity,implement,
review,report}.go`, `cmd/worker/{config,main}.go`; capture fixture tests.

**Interfaces:** Harness request accepts a narrow observation sink. Capture session
allocates session ID before launch, persists supplied context/configuration, and
mirrors contents in reconstructable 16KiB chunks to matching container streams.
Agent invocation validates a typed answer through an acceptance callback, so
capture can distinguish exit, final response validity and accepted durable answer.
Session metadata copies sanitized model/provider/CLI settings at that invocation.

- [ ] Test Codex args include --json; separate concurrent stdout/stderr; split
  UTF8/binary/long/no-newline records; incomplete final line; cancellation/failed
  process; original raw stream artifacts; output preceding process exit. Preserve
  current process-group cancellation/fresh home/final-answer/schema behavior.
- [ ] Test captured prompt/instruction/schema/final-answer/log chunks reconstruct
  exactly, including artifact-backed content. Never log secrets/environment or
  provider URL credentials/query. Sender retry must not log source contents again.
- [ ] Test outbox failure before launch prevents launching. After launch, failure
  keeps draining/logging and exposes degradation/gaps when delivery recovers,
  without turning accepted work into a retry. Receipt recovery creates no session.
- [ ] Implement capture for Codex and mock only; leave Claude behavior unchanged.
  Join sender and stream drains; keep unsent records on worker shutdown.
- [ ] Run harness/agent/capture/worker tests and race; commit `feat(capture): retain
  Codex sessions, raw streams and acceptance history`.

## Task 7: Temporal collection and run-local GitHub evidence

**Files:** create `internal/schedulerhistory/{collector,transform,identity}.go`,
tests with recorded provider fixtures; extend repository checkpoints and API root.

**Interfaces:** Collector uses narrow SDK-client consumer interface, paginates
FactoryWorkflowV1 visibility, reads each tracked execution history, and atomically
persists original event records/checkpoint. First enable persists capture start;
discover newly started and then-open executions. Deterministic domain IDs match
worker derivation. Track expired histories and collection errors explicitly.

- [ ] Test visibility pagination/eventual discovery, 16-request bound, long poll
  cancellation, collector restart and duplicate pages, failed/expired executions,
  and accepted snapshot dedupe. A completed early step survives later job failure.
- [ ] Normalize relevant workflow/activity/timer/cancel events; preserve all other
  raw history. Decode accepted definition.Execution and typed Git/PR/CI payloads
  without extra GitHub calls. Record each retry/phase independently; distinguish
  pending activity snapshots from authoritative worker attempts.
- [ ] Run adapter/real-DB checkpoint tests; commit `feat(history): import Temporal
  execution and activity evidence`.

## Task 8: History queries and resumable live delivery

**Files:** implement `internal/api/{history,history_wire,history_stream}.go`;
extend history query service/repository and tests.

**Interfaces:** Generated query operations use default100/max500 pages and
server publication cursors. Repository queries filter repository/status and
job/session/attempt/source/type/raw-output. History responses expose projections,
processing/collection completeness, model provenance and scoped token totals.
SSE generated response visitor sends id/event/data framing with the same Event
schema, Last-Event-ID resume, 15-second comments and bounded write deadlines.

- [ ] Real DB + generated-client tests cover concurrent inserts across pagination,
  missing/provisional jobs, summaries after reprocessing, source diagnostics and
  original artifact downloads, unknown usage/model and failed attempt history.
- [ ] Real HTTP tests cover history→SSE handoff, reconnect after cursor, multiple
  watchers, idle cancellation, heartbeat, slow-reader disconnection and clean
  response ownership. Preserve Flusher/ResponseController through status wrapper;
  never block database capture on a slow reader.
- [ ] Implement cancellable250ms tailing of committed events; stable cursor state
  does not depend on notifications. Test headers before first event.
- [ ] Run API/DB/race tests; commit `feat(api): query and stream execution history`.

## Task 9: Compose, migration deployment and end-to-end verification

**Files:** `Dockerfile`, Compose files, `tests/ci/compose.yaml`, CI, README,
`tests/integration` and `scripts/ci-integration.sh` as needed.

- [ ] Build migration executable and embed SQL. Compose runs explicit migrations
  after PostgreSQL readiness and before API. Wire shared ingestion token/URL,
  durable outbox/database volumes and writable API artifacts for large scheduler
  records. Add DB tests to CI without external credentials.
- [ ] Extend mock recovery probe to assert stored accepted snapshot/repository,
  original records, two attempts, session/model policy, usage unknown, Git/PR/CI
  observations and live event replay. Restart API with pending worker records and
  prove eventual delivery without repeating accepted agent work.
- [ ] Document opt-in config, explicit migrate/reprocess commands, AGENT_MODEL
  example, storage/retention limits and actual Loki deployment verification gap.
- [ ] Run generation-clean, full tests, race, vet, Compose validation, isolated
  PostgreSQL and factory recovery/replay probes. Record exact results and any
  remaining rollout limitation. Commit `build(history): verify durable factory
  capture and live history end to end`.
- [ ] Request one fresh whole-branch review using the native execution method;
  reproduce/fix material findings, rerun relevant verification and leave the
  complete work committed on the same feature branch.

## Execution

Continue native execution as already selected. The user explicitly asked to keep
going with the approved capture scope; do not stop at another prerequisite
milestone or reopen routine implementation choices. Keep the execution ledger
and preserve independently testable commits. This plan covers all remaining
capture work; deployment IaC and Loki scraper verification remain external.
