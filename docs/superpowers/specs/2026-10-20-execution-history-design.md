# Execution history foundation — Codex first

Status: Approved for implementation in this conversation. The OpenAPI foundation
and scoped structured logging are implemented; collection/history work continues
on the same `feat/execution-history` branch.

Prerequisite: the independently reviewable
[OpenAPI-first REST foundation](2026-10-20-openapi-foundation-design.md), with its
contract in `api/openapi.yaml`, precedes the history implementation here.

## Purpose and first delivery

Briquettes is becoming the control room for a software factory. Its backend
must retain the evidence needed to inspect a job, watch an agent work, compare
attempts, and eventually support assessment agents and execution controls.
Grafana remains useful for operational investigation; all captured agent stdout
and stderr, supplied prompts/context, and agent-session metadata must also reach
container output for the existing Loki scraper. Loki is an additional destination
for the full captured agent-session record, not merely infrastructure errors or
a summary of the agent's work.

This delivery builds centralized capture, storage, source transforms, history
queries, and live history delivery. Capture Codex only. Do not implement Claude
capture or transforms, a web UI, login, session messaging, step restart, product
grouping, or assessment bots in this delivery. Preserve the existing Claude
execution path. Repository is a filterable job association, not a mandatory
top-level product boundary.

Success is a new Codex job whose supplied context, raw output, messages, exposed
tool activity, reported usage, failed attempts, outputs, and orchestration
history are retrievable through the API while it runs and after it finishes.
No historical backfill or deterministic replay is promised.

## Architecture and ownership

```text
Codex process -> worker capture -> durable worker outbox -> HTTP ingestion
                                                            |
Temporal history API -> background collector ----------------+
                                                            v
                                              PostgreSQL source_records
                                                            |
                                                versioned transforms
                                                            v
                                              execution_events + summaries
                                                            |
                                              history queries / SSE

Captured agent output + supplied context + session metadata
                             -> container output -> existing scraper -> Loki
Large content and completed raw logs -> existing shared artifact storage
```

Extend the existing API executable. It hosts ingestion, source processing,
history reads, SSE, and a background Temporal collector. Start with one API
replica and one PostgreSQL database; no broker or additional application service
is required. PostgreSQL may be deployment-provided. Compose supplies a dedicated
PostgreSQL service and durable volume for development and integration tests.

Workers have no database credentials. They post batches to an authenticated
internal API endpoint. API and workers retain the existing shared artifact
storage arrangement. Large records use artifact references instead of HTTP
requests with unbounded bodies.

Use a history domain module for records, ingestion, storage, processing, and
queries. Keep Temporal-specific collection and correlation in a separate adapter;
do not import Temporal types into public history contracts. Worker capture owns
the durable outbox and HTTP delivery. Codex capture exposes original records,
not application-specific normalized event types. Transform Codex records in the
central service. These are ordinary modules within the existing executables,
not new services or a general plugin system.

Follow `AGENTS.md` for implementation standards. Within history, services own
ingestion, processing and query behavior; PostgreSQL repositories own SQL,
transaction and checkpoint persistence. Keep transport types and scheduler
adapters separate from those application/persistence responsibilities.

### Grafana Tempo and OTLP boundary

Deploying Tempo, configuring an OpenTelemetry/Alloy collector, routing OTLP,
retention, and Grafana data sources belongs to deployment infrastructure and is
outside this iteration. Adding application spans, exporters, and trace-context
propagation is separate application instrumentation work, also deferred. Neither
is a prerequisite for durable execution-history capture.

Allow optional `trace_id` and `span_id` correlation fields on ingestion envelopes
and history records when supplied by existing instrumentation. Preserve them
through processing; do not synthesize trace context from job IDs or treat one
job as necessarily having exactly one trace. Absent tracing leaves these fields
empty. Execution history and container log delivery work without Tempo or OTLP.

## Identity and sources of truth

Public concepts are `job_id`, `execution_id`, `step_id`, `visit`, `attempt_id`,
and `session_id`. An execution is one scheduler execution of a job; an attempt
is one activity attempt; a session is one actual invocation of Codex.

Job IDs already match Temporal Workflow IDs. Preserve that mapping without
making it a public dependency. Store provider execution/activity identifiers,
namespace, attempt number, and source history event IDs in execution references.
Use deterministic opaque IDs derived from provider reference tuples for
executions and activity attempts, so the collector and worker can identify the
same attempt independently. Generate and durably record a session ID before
launching Codex. Preserve provider thread/item/tool IDs within source records
and normalized payloads for linking messages and tool results.

Do not add attempt identity to existing logical invocation receipt or workspace
keys. A receipt recovery does not create a fictional Codex session. Existing
checkout, agent, commit, and push activity identities remain unchanged.

Temporal remains authoritative for scheduling and job execution status. Its
accepted `definition.Execution` start input is the canonical frozen request,
workflow, source revision, and worker configuration. Populate job history from
that input rather than introducing a database/Temporal dual write at submission.
Repeated submissions cannot replace the accepted snapshot.

### Repository and GitHub boundary

Capture repository and GitHub facts already observed while executing a job.
They are part of the job's evidence, not a live mirror of GitHub:

- Repository locator from accepted inputs, workflow source repository/path and
  exact source commit, requested base/working branches, and prepared candidate
  repository, base commit, working branch, and exact candidate commit.
- Checkout, commit, and push inputs/outcomes and the candidate references each
  phase produced; retain the progression across visits rather than just the
  latest SHA. Preserve commit messages already supplied to the commit activity.
- PR creation/reconciliation inputs (base branch, candidate, proposed title and
  body), outcome, and returned URL. Proposed PR text is not evidence that the
  remote PR still has that text. Record a PR number/provider repository ID only
  if actually supplied by an existing source; no additional GitHub lookup is
  required for this iteration.
- Existing CI inspection inputs and outputs: inspected candidate commit,
  observed overall status/feedback, check names, sources, app IDs, statuses,
  conclusions and URLs, plus available diagnostic/log artifact references.
  Preserve successive observations and existing truncation/availability limits;
  do not label bounded CI diagnostics as a complete GitHub Actions log archive.
- Supplied issue/task URLs and feedback as original job/agent input, without
  assuming that an issue URL identifies a GitHub issue.

These facts come from the frozen job and existing typed activity inputs/results
imported through orchestration history. They do not require a new GitHub
collector. A separate future GitHub integration can add webhooks, ongoing PR
state, comments, reviews, merges, issue bodies/updates, complete Actions logs,
and repository-wide analytics. Those external observations will attach to the
same repository/commit/PR references without rewriting what the run observed.

Workers are authoritative for session launch, supplied prompt, CLI records,
process exit, and response validation/acceptance. They capture attempts directly:
Temporal history does not necessarily expose every intermediate activity retry
as a separate complete lifecycle. Keep process exit, accepted response, and
successful step completion as separate facts.

## Raw collection and normalized records

Use a common versioned ingestion envelope containing a stable record ID, source,
source format/version, job/execution/attempt/session references where applicable,
capture time, source sequence, encoding, and the original record or artifact
reference. Source names initially cover `worker`, `codex`, and `scheduler`.

The envelope is standardized. The source body remains source-specific. Preserve
original bytes for CLI records; JSONB alone is not byte-preserving. Scheduler
records retain their original serialized event and provider reference.

Use JSON for the ingestion envelope and normalized event wire format in this
iteration, with schemas owned by OpenAPI and generated Go types/clients. Use
base64 for byte-preserving inline bodies that cannot be represented directly as
JSON text, and artifact references for large bodies. No Protobuf schema, binary
event transport, gRPC service, or second event-code-generation toolchain is
introduced. Temporal's original provider records may still use their native
serialization inside an opaque source body; the application envelope remains JSON.

| Storage | Responsibility |
| --- | --- |
| `jobs`, `executions` | Accepted job snapshot, repository association, scheduler execution references and status projection |
| `step_visits`, `activity_attempts`, `agent_sessions` | Logical visits, separately retried execution phases, actual Codex sessions and reported usage |
| `source_records` | Immutable original envelopes/bodies or artifact references, uniqueness keys, receive time |
| `source_processing` | Transform version, processing status and diagnostic; original source bodies remain immutable |
| `execution_events` | Normalized timeline entries linked to their source record and transform generation |
| Artifact references and collector checkpoints | Existing content-addressed objects and durable collection positions |

Common query columns include job/execution/visit/attempt/session identity, source,
event type, source sequence, occurred time when known, receive time, and a
database publication cursor. Normalized event-specific content uses JSONB.
One source record may generate zero, one, or multiple events.

The API commits original records before acknowledging ingestion. A background
processor independently converts pending records into normalized entries and
summary projections in a transaction. Invalid envelopes are rejected; an unknown
provider message is retained with `unsupported` status. Malformed provider JSON
is retained as raw output and marked `failed`, not an agent execution failure.
The terminal feed can still show raw chunks when semantic interpretation fails.

Transform known Codex message, command execution, file change, exposed MCP tool,
usage, error, and lifecycle records. Retain other item types as source records;
do not invent tool events absent from the protocol. Store the pinned CLI version
with capture. Fixture tests must reflect the Docker image version, not merely
current documentation or the developer's installed CLI.

Normalize worker records for supplied context, session/process lifecycle, and
response acceptance. Normalize selected scheduler records for execution/activity
lifecycle, timers relevant to waiting, and cancellation. Internal workflow-task
bookkeeping remains in raw history and out of the default application feed.

Transform versions support explicit reprocessing. Write a replacement generation
and atomically select it for reads and summaries; do not append duplicates to the
visible history or add usage totals a second time. Retain unsupported/failed
records so processing improvements do not require rerunning an agent.

## Codex and worker capture

Extend the existing Codex invocation with `--json`; retain the existing sandbox,
schema validation, final-answer file, process group cancellation, and fresh-home
behavior. Read stdout and stderr separately and drain both concurrently. Do not
mix stderr diagnostics into the JSON parser.

Before process launch, save the assembled prompt, supplied instruction contents,
result schema, backend/model configuration, and source/candidate references.
This records the input Briquettes supplies, not a claim to capture hidden
model reasoning or Codex's complete internal context. Do not collect credentials
or the entire process environment. Preserve original stdout and stderr with
stream and capture-order metadata; expose raw chunks for terminal viewing and
seal completed stream artifacts for downloads. Flush available capture on
failure and cancellation as well as success. Never retain/reuse the native home
as conversational memory.

Forward every captured stdout/stderr chunk to the corresponding container stream
in a structured log envelope with identity, stream, chunk sequence, encoding,
and content. Chunk long/binary output without silently dropping it. Ordering
within each stream is preserved; merged stdout/stderr ordering is observational.
Emit the supplied prompt, instruction contents, result schema, session/model
metadata, reported usage, final response, and validation/acceptance outcome to
container logs as well. Prompt/context logging is explicit worker capture:
these inputs do not necessarily appear in Codex stdout. For source data already
mirrored through raw output, reuse its record identity/reference rather than
requiring an additional duplicate full-body log entry.

Mirror actual contents, including content kept in artifact storage; logging
only an artifact URL or reference does not satisfy this requirement. The capture
layer logs full content in bounded, reconstructable chunks with stable record
IDs, part numbers, stream/source identity, and encoding. Preserve job, execution,
step/visit, attempt, session and worker references where applicable. Large
prompts, tool results, and final answers must not be silently summarized or
truncated for Loki. Existing source limits still apply: a tool result that Codex
itself truncates cannot be reconstructed by logging. Do not emit credentials or
private environment/configuration dumps as part of capture.

Worker capture owns these log emissions so an API outage does not prevent them.
The ingestion API does not echo every received batch into logs, avoiding a
second copy for every delivery retry. Keep ordinary API/worker/collector service
logs on the existing container logging path, adding execution references when
they concern a job. Loki availability/retention remains deployment-controlled;
central history does not depend on reading those logs back from Loki.
Mock capture produces representative lifecycle, output, and usage-unknown records
for integration tests without a model call. Claude keeps its current behavior
and is explicitly outside the capture acceptance criteria.

Usage is recorded as reported, including available input/cached/output counts,
report scope and completeness. Summaries use the latest authoritative total for
a scope, not the sum of cumulative updates. Missing usage and unreported model
selection remain unknown. Cost estimation is deferred.

### Model and execution configuration

Record model metadata per session, not only per worker or job; deployment
configuration can change between attempts. Keep separate fields for the
requested model and any effective model reported by Codex, with the evidence
source. Record explicit reasoning-effort and other supported model settings
when configured or reported, backend, CLI version, worker ID/revision, and a
credential-free provider/gateway identity. Do not store auth headers, API keys,
full private configuration files, or URL credentials/query secrets.

Currently `AGENT_MODEL` can be empty and Codex may select a default. Retain that
behavior: record `default` as the selection policy and leave the model identity
unknown unless a trusted capture source reports it. Do not infer identity from
the current deployment's settings later. For deployments that require a known
requested model, configure `AGENT_MODEL` explicitly; the implementation docs
must show this setting in the captured-run example. A gateway may route a model
alias differently; recording the requested model is not proof of the underlying
provider's actual model. Preserve requested/reported disagreements as evidence.

Session/history responses expose model identity, provenance and completeness,
alongside token usage. Changes between attempts remain visible and can support
future comparisons without grouping unknown models under a guessed default.

## Delivery, persistence, and failures

Write pending envelopes and associated content durably under the worker's
persistent storage, outside the repository and temporary session home. Start a
background sender with the worker; replay pending records on restart. Allocate
record IDs and source sequences before sending and keep them stable on retry.
Delete acknowledged outbox data only after the API has committed the record and
its referenced artifacts are durable. This protects against process/pod
replacement with the volume retained, not loss of the volume itself.

Use at-least-once delivery. Equal IDs with equal contents acknowledge
idempotently; equal IDs with different contents are conflicts. Quarantine a
permanently rejected record with its diagnostic without blocking unrelated
sessions. API/database outages leave records pending, never trigger model work
again merely to recreate history, and do not block existing job status/cancel
endpoints. A stalled transform does not prevent raw ingestion.

Outbox capacity is bounded and observable. If it cannot establish durable
capture before launch, do not launch a new session. If persistent capture fails
during a session, continue draining to container logs and let the existing
execution finish; expose capture degradation and any known sequence gaps when
delivery resumes. Do not claim complete history in that case or terminate and
retry successful work solely for telemetry. Exhaustion/loss is an explicit
limitation; finite buffers cannot promise unlimited outage tolerance.

Use server-assigned publication cursors for history and SSE, not provider
timestamps. Serialize cursor allocation/publication inside a database transaction
so a later commit cannot appear behind a cursor already delivered to a client.
Per-source sequence and causal/provider references explain ordering; the UI must
not infer causality from clocks on different machines.

## Temporal history collection

The API background collector discovers `FactoryWorkflowV1` executions from the
configured namespace through paginated visibility scans, then reads history
through the supported history API, long-polling active executions. Rescan the
capture window so eventual visibility and missed submission notifications do
not lose jobs. Worker records may create provisional identity rows; fill them
from the accepted start snapshot when available without losing early records.

Persist source records and collection checkpoints in one transaction. Use the
provider execution reference plus history event ID as the uniqueness key.
Store all available raw history records; expose the relevant subset through
the scheduler transform. Import final workflow outputs and Git/PR/CI references
from the existing typed activity and workflow results. A job failure must not
erase earlier completed steps.

Set a durable capture-start time at first enablement; discover executions started
after that point and executions still open then. Resume tracked executions after
restart. History already expired before collection is explicitly unavailable.
Poll active activity metadata where needed for an in-progress display; label it
as a snapshot, not a durable source event or complete attempt history.

## API, live delivery, and deployment

### OpenAPI-first contract

Define the HTTP API contract in a checked-in OpenAPI specification before writing
handlers or client integration. OpenAPI is the source of truth for routes,
parameters, request/response schemas, errors, authentication requirements,
pagination and live-stream framing. Cover the existing application-owned HTTP
routes as well as the new history routes; preserve existing externally visible
behavior. The SDK-owned A2A JSON-RPC protocol remains governed by A2A and its SDK
rather than being redesigned as REST operations.

The contract includes the common source-record ingestion envelope, original-body
encoding/artifact alternatives, model metadata and provenance, normalized event
types and versioning, acknowledgement/conflict semantics, read filters/cursors,
and SSE resume/heartbeat behavior. OpenAPI's streaming documentation must include
the actual event-stream wire examples; do not describe SSE as an ordinary JSON
response. Validate the specification in CI and test implementation conformance.
The standalone foundation design selects OpenAPI 3.1.0 and oapi-codegen v2.8.0,
following Findur's standard-library/strict-server generation convention, before
the implementation plan fixes generated types and handler interfaces.

Generation is a required implementation approach, not merely optional client
support or documentation added after handlers. Generate Go wire models, routing
and server interfaces with typed requests/responses, and a Go HTTP client from
the specification. Implement the generated server interface in thin transport
adapters over the existing application services. Generated transport types do
not replace workflow/domain/receipt types or pull HTTP dependencies into the
orchestrator and workers' business logic. Use explicit boundary conversion.

First migrate the existing REST surface (health, service information, job
submission/status/cancellation, and artifact downloads) to the generated server
with behavioral parity. Switch the REST path of `cmd/submit` to the generated
client while preserving its A2A SDK path. Then extend the same OpenAPI contract
and generation workflow for history ingestion/reads/streaming; workers use the
generated ingestion client. This contract/generation migration is an independent
first delivery and must work without PostgreSQL or history enabled.

Keep generated Go code checked in and clearly marked, pin the generator as a Go
tool dependency, and provide one reproducible `go generate` entrypoint. CI
validates the spec and fails if regeneration changes checked-in output. Do not
hand-edit generated files or maintain parallel handwritten REST DTOs/routes.
Generation does not substitute for runtime schema validation, semantic/business
validation, auth enforcement, or response-contract tests. Include those in the
server wiring and verification. If SSE requires custom streaming serialization,
implement the generated response/stream extension point rather than bypassing
the declared route and maintaining an undocumented parallel protocol.

Use the standalone foundation's generated server/client package. Verify streaming
artifact responses in that migration and SSE response visitors in the history
delivery; do not promise automatic streaming behavior based solely on a
generator's development README.

Define and validate the history contract before implementing database, capture,
or handler code. Database shape follows the agreed domain/contract rather than
becoming the public wire schema by accident. Preserve the approved boundaries
and record implementation rulings in the execution ledger.

Add `POST /internal/history/records` for authenticated batch ingestion. Keep
batch sizes bounded and accept typed inline data or existing artifact references.
Use a deployment-provided bearer credential shared with workers for this first
trusted-factory iteration. Do not expose this endpoint as unauthenticated public
ingestion. User-facing login and permission management remain separate work.

Keep existing submit/status/cancel/artifact routes compatible. Add:

- `GET /jobs`: cursor-paginated recorded jobs, filterable by repository/status.
- `GET /jobs/{id}/history`: execution, visit, attempt, session and usage summaries,
  including collection/processing completeness.
- `GET /jobs/{id}/events`: cursor-paginated normalized timeline; filter by session,
  attempt, source, type, or raw-output inclusion.
- `GET /jobs/{id}/events/stream`: SSE using the same event shape and persisted
  cursor, with resume through `Last-Event-ID` and heartbeat comments.
- `GET /jobs/{id}/source-records/{record}`: original source record and processing
  diagnostic; large content uses the existing artifact download endpoint.

Live delivery tails committed PostgreSQL events. Notifications may wake readers,
but are not the record of delivery. Reconnecting, opening history then following,
and slow readers must not lose events. Apply backpressure to/disconnect slow
browser streams and let them resume; never block capture on browser speed.

Enable history with explicit database/ingestion configuration. Existing
deployments without it retain their API contracts. Once enabled, initialize the
history schema through explicit versioned SQL migrations, not automatic DDL from
individual ingestion requests. Use pgx for PostgreSQL access. API shutdown stops
collection/processing and drains requests; workers retain unsent outbox data.

Use `github.com/golang-migrate/migrate/v4` v4.20.1, as in Findur, for database
migrations, with its PostgreSQL driver and Go library invoked by the explicit
migration command.
Database migrations are mandatory. Check ordered, immutable SQL migration files
into the repository; track applied versions and serialize migration execution
with a database lock. Provide an explicit migration command used by deployment
before starting the new API version. Startup checks schema compatibility and
reports a clear failure for a missing/incompatible history schema rather than
creating or altering tables implicitly. Test both an empty database and upgrade
from the previous supported schema with existing source records, events and
checkpoints retained. Schema migrations and versioned source-event transforms
are distinct mechanisms: evolving a parser is not a database migration. Pin the
library version in the history implementation plan; the standalone OpenAPI
delivery introduces neither PostgreSQL nor database migrations.

Compose wires database readiness, API credentials, worker ingestion URL, and
persistent database/outbox storage. Keep application/public ports on the existing
trusted ingress boundary. Multi-replica collection coordination and deployment
IaC outside this repository are deferred. Keep history for this iteration;
automatic retention/deletion and archival policies are separate work.

Define protocol names, media types, filesystem conventions, and operational
limits as named constants in their owning packages. Literal external-contract
expectations belong in tests, per AGENTS.md.

Initial operational defaults are: 16 KiB raw-output chunks; 256 KiB maximum
inline source body; 16 MiB maximum source record for semantic parsing; 128
records or 4 MiB per ingestion batch, whichever is reached first; and a 250 ms
sender flush interval. Larger original bodies are retained as artifacts. Bodies
above the parsing limit remain downloadable and explicitly unsupported, rather
than silently truncated. Stream framing must not buffer such bodies wholly in
memory. Reference byte limits apply before base64 expansion; enforce a separate
8 MiB HTTP request limit.

The durable outbox defaults to 1 GiB pending data per worker. Fsync records before
they become eligible for sending; its capture methods return only after the
local record is durable. Use a 10-second HTTP delivery timeout and capped
exponential retry delay from 1 to 30 seconds. Normalization and SSE database
tailing poll at 250 ms when idle; SSE emits a heartbeat every 15 seconds.
History pages default to 100 entries with a maximum of 500. The collector
rescans discovery every 30 seconds, with at most 16 concurrent history requests;
tracked executions exceeding that concurrency share bounded polling slots.
These defaults are independent domain/operational constants even where numeric
values match. Expose outbox capacity and ingestion location/credentials as
deployment configuration; other limits remain implementation constants for v1.

## Verification and implementation sequencing

Build reviewable slices in this order: OpenAPI contract; storage/ingestion; durable worker capture
and Codex transforms; orchestration import; history queries/live delivery.
Each slice includes its configuration and integration tests. This design is
reviewed before writing the task-by-task Superpowers implementation plan.

Required checks cover:

- PostgreSQL migrations; raw byte preservation; atomic acknowledgement; duplicate
  and conflicting delivery; transform failure/unknown record and reprocessing.
- OpenAPI validity, reproducible generation with a clean diff, generated REST
  server/client round trips for existing routes, request/response conformance,
  binary artifact streaming and headers, unchanged A2A behavior, and the existing
  body-size/unknown-field/error behaviors during the API migration.
- Pinned Codex fixtures for messages, commands/results, exposed tools, usage,
  malformed and oversized records, partial final output, and unknown types.
- Exact supplied context; receipt recovery without a new session; two attempts
  retained independently; final response validation failures distinct from exit.
- Repository/workflow source and candidate revision lineage, PR inputs/URL,
  successive bounded CI observations and artifact links, with no extra GitHub
  synchronization requests. Model metadata with explicit/default selection,
  requested/reported disagreement, changes between attempts, and no credentials.
- Concurrent stdout/stderr draining, long/no-newline/binary output, cancellation,
  failed processes, all output plus supplied prompts/context, session/model
  metadata, usage and acceptance outcomes mirrored to container streams,
  reconstructable content across chunk boundaries, no API-ingestion echo on
  retries, and no real model credentials required in integration tests.
- API/database outage and worker restart with pending data; duplicate resend;
  full/unwritable outbox and explicit capture incompleteness.
- Collector restart, pagination, delayed visibility, duplicate submission,
  independent Git phase identities, retries, failed jobs, and expired history.
- Stable history pagination under concurrent commits; history-to-SSE handoff,
  reconnect, multiple watchers, slow readers, processing lag, and usage totals.
- Existing Go tests, relevant race tests, vet, Compose validation, and the
  isolated recovery/replay integration probe. Inspect real Loki ingestion in
  the deployed environment; local stdout tests alone do not prove scraper delivery.

## Source references

- [Codex machine-readable output](https://learn.chatgpt.com/docs/non-interactive-mode):
  JSON Lines output, item types, final-message file and usage. Validate against
  the pinned deployed version before relying on current documented fields.
- [Temporal history API](https://github.com/temporalio/api/blob/master/temporal/api/workflowservice/v1/request_response.proto):
  history retrieval and long polling.
- [CloudEvents](https://github.com/cloudevents/spec/blob/main/cloudevents/spec.md):
  precedent for a common envelope around source-specific data. The proposed
  envelope is application-defined; this design does not claim CloudEvents compliance.
- [PostgreSQL JSON types](https://www.postgresql.org/docs/current/datatype-json.html):
  JSONB querying/indexing and its distinction from preserving original bytes.

The HTTP ingestion route, database layout, and combined timeline are explicit
Briquettes design choices, not a prescribed Temporal or Codex architecture.
