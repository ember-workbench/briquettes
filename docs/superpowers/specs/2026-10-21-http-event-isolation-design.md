# HTTP event delivery and worker storage isolation

Status: Approved for implementation planning on 2026-10-21.

## Factory requirements

Briquettes supplies an AI factory management application with live agent
activity, run statistics, comparisons across providers and models, and evidence
that assessment agents can query to suggest improvements. Persist both complete
provider records and normalized events. Retain supplied prompts/context and
worker-generated session, model, process, and response-acceptance facts.

Workers deliver event data over HTTP. API and worker processes have independent
filesystems. Container stdout/stderr supply diagnostic logs to the deployment's
Grafana logging pipeline. Complete terminal archive files are unnecessary.

This design supersedes the shared-artifact transport and terminal archive
requirements in the [original execution-history design](2026-10-20-execution-history-design.md).
It preserves that design's durable capture, persisted normalization, summaries,
Temporal collection, versioned interpretation, and explicit reprocessing.

## Architecture

```text
Codex JSON events + supplied context + worker session/model facts
    -> private durable worker outbox
    -> authenticated HTTP ingestion
    -> immutable originals in API-owned storage
    -> existing API background processor and provider transforms
    -> normalized events and summaries in PostgreSQL
    -> history queries, SSE, statistics, and assessment consumers

Process stdout/stderr + application logs
    -> container output -> deployment log collection -> Grafana
```

The normalization processor remains inside the API executable and uses existing
PostgreSQL processing state. No NATS, additional application service, or new
message broker is introduced. Acknowledgement of ingestion means the original
record and its referenced content are durable, independently of interpretation.
Retain the existing in-house parser and provider transforms; do not introduce a
third-party event parsing dependency in this change.

## Responsibilities to preserve

| Responsibility | Why it remains |
| --- | --- |
| Immutable original records | Preserve every provider field and permit inspection and improved interpretation without rerunning agents. |
| Provider transforms | Supply common event semantics for multiple providers and downstream consumers. |
| Persisted normalized events and summaries | Support indexed queries, statistics, and repeated assessment workloads. |
| Background processing | Allow capture to continue through interpretation failures or processing lag. |
| Transform versions and replacement generations | Reinterpret originals and replace derived events without double-counting usage; preserve the previous successful interpretation if replacement fails. |
| Private durable outbox | Survive temporary API outages and worker replacement with its private volume retained. |
| Event identity, source sequence, and commit-ordered publication cursors | Make retries idempotent and history/SSE resumption reliable. |
| Temporal collector and projections | Preserve frozen execution inputs, orchestration facts, retry correlation, and observed results. |

Separate originals and normalized records serve different consumers. Their
existence is not itself redundant capture. The redundant records targeted here
are raw terminal chunks and complete terminal archives alongside Codex JSON
source records.

## Remove terminal archive capture

Continue concurrently draining stdout and stderr, preserving cancellation and
process-group cleanup. Extract complete Codex JSONL records from stdout and
retain each original record, including unknown event/item types and fields.
Stderr remains diagnostic output and does not enter the Codex JSON parser.

Remove `output.chunk` records from new HTTP history capture and remove new
`streams.completed` archive records. Remove complete per-stream temporary files
and artifact publication from `capture.Session.ProcessExited`. Preserve session
start/context, process exit, final response, acceptance, capture diagnostics,
session completion, and reported usage. Tool output contained in a Codex JSON
event remains part of that event and reaches the API in full.

Remove full `harness.log` accumulation from the captured execution path. Private
temporary files needed to frame a large JSONL record or complete a pending
delivery remain permitted; these are bounded delivery state rather than session
archives. Existing historical terminal records and artifacts remain readable.

Process output must reach the corresponding container stream independently of
history ingestion being enabled or available. Preserve reconstructable content,
job/session correlation when available, and bounded log entries. Avoid emitting
the same content twice when moving logging responsibility out of capture.
Preserve the existing Claude execution path and provide container output there
without adding Claude event capture or a Claude normalization adapter in this
change. Actual arrival and retention in Grafana require deployment verification.

## Transfer large content over HTTP

Keep the existing generated JSON batch ingestion client and endpoint. Small
bodies may remain inline. An inline threshold is a representation optimization,
not a reason for a worker and API to share files.
Use a 4 MiB inline cutoff, agreed on 2026-10-21. Larger original bodies live in
API-owned artifact storage; PostgreSQL retains their references and metadata.

Add an authenticated binary content upload operation in `api/openapi.yaml`, then
generate the Go client, wire types, and server interface. Proposed route:
`POST /internal/jobs/{id}/artifacts`. The request streams bytes with their content
type; the response returns the existing job-scoped `artifact.Ref` shape after
durable storage. The API computes content identity/digest with the existing store.
Repeating the same upload yields the same reference. Use the internal ingestion
credential boundary for this operation and preserve job-scoped download checks.

The worker stages a large body in its private outbox before considering its
record captured. The sender uploads that body, verifies the returned reference
against its expected content identity, then submits the source envelope using
that reference. The API resolves references solely from API-owned storage.

The following acknowledgement boundaries are distinct:

1. Private outbox persistence establishes capture before session launch or before
   considering an observed record durably queued.
2. Content upload acknowledgement establishes API ownership of those bytes.
3. Source-record ingestion acknowledgement establishes the committed original.
4. Background publication establishes the normalized interpretation and summaries.

An upload acknowledgement alone never permits deleting the local record/body.
Delete pending content only after its source-record acknowledgement. Lost
upload/envelope responses and restarts must safely repeat delivery using stable
identities. A partially completed upload must never become a valid artifact.

Count staged body bytes as well as envelopes against private outbox capacity.
Retained quarantined content remains attributable and counted. Preserve explicit
capture-incompleteness reporting when finite storage is exhausted. Delivery or
interpretation failures after launch must not turn successful model work into a
new model invocation.

Bound request sizes, streaming memory, upload duration, parsing memory, and
outbox capacity with named package-owned limits. The implementation plan must
state the initial upload bound and its relationship to existing API, outbox,
parser, and SSE limits. Handle multi-megabyte events through HTTP; exceeding a
declared bound must report an explicit error while preserving pending data for
recovery. No fallback refers to a worker filesystem path. No retention promise
covers unlimited outages or loss of a worker volume.

## Reports and private recovery state

The report operation currently publishes Markdown through its local
`artifact.Store`. It must use the API content upload operation before publishing
a successful durable report reference. Stage an accepted report privately so an
upload failure or lost response can recover delivery without launching another
agent session. Completion receipts must retain their identity/input checks.

Keep invocation recovery receipts, accepted implementation receipts, workspace
leases, and delivery state on the owning worker's private persistent storage.
Use narrow consumer interfaces to separate content publication from receipt
persistence; composition roots construct the local and HTTP implementations.
The API must not read worker receipts or workspaces.

The API's artifact store remains local to the API deployment. Temporal collection
already runs there and may continue storing its large source bodies there.
Remove the common artifact mount from worker services in development and CI
Compose. Give required worker recovery state private persistent locations. The
API and workers must have no common writable artifact volume.

## Normalization and event access

Preserve the present normalization/publication lifecycle during the isolation
change. Keep failed/unsupported originals accessible and retain their diagnostic
status. Preserve exact source access for large bodies referenced by timeline
events. Document the source retrieval path so frontend and assessment consumers
can obtain full content instead of mistaking a reference for missing output.

Provider-neutral payload schemas are a separate follow-up: the current Codex
transform mostly standardizes event names while retaining provider-specific
payloads. Before implementing another provider adapter, define common message,
tool invocation/result, usage, and lifecycle payloads in OpenAPI. They must retain
source references, correlation identities, tool/item linkage, unknown-value
semantics, and provider-specific evidence. This isolation change does not claim
that the existing payloads already provide that complete common schema.

## Contracts and existing data

Define the upload operation and any changed configuration/contracts before code
changes and regenerate reproducibly. Preserve existing source-record ingestion,
history reads, SSE cursors, and artifact downloads wherever their behavior is
still applicable. New capture stops producing terminal archives; readers retain
support for previously persisted archive/chunk records and references.

Do not rewrite applied SQL migrations. Any required persistence changes use new
ordered up/down migrations and data-preserving upgrade checks. Existing API-side
artifact content must remain available. Deployment must move legacy shared
content to API ownership before removing the old volume arrangement. Private
worker receipts must be retained during that transition.

## Verification required before completion

- Run API and workers with distinct volumes. Verify an operating-system mount
  boundary, not merely different subdirectories of the same shared volume.
- Capture supplied prompts/context, model metadata, all representative Codex
  events, process outcome, and response acceptance. Tool arguments, results,
  large output, unknown fields, and original numeric precision survive delivery.
- Exercise bodies larger than both the current 256 KiB inline threshold and
  64 KiB timeline payload threshold, plus a multi-megabyte JSONL record, through
  HTTP upload, original retrieval, normalization, and frontend content retrieval.
- Interrupt uploads and lose successful responses. Restart workers/API and retry
  identical uploads and records. Verify no truncated objects, missing originals,
  duplicate visible events, double-counted usage, or repeated model work.
- Verify outbox capacity includes staged content and preserves diagnostics for
  full/unwritable storage without abandoning stdout/stderr draining.
- Recover an accepted report across an API outage and verify its API download
  without another model invocation. Recover ordinary invocation/Git receipts from
  private worker storage.
- Assert no new raw terminal history chunks or completed stream archives; verify
  stdout/stderr container emissions with history enabled, disabled, and offline.
- Preserve transform failure recovery, replacement generations, session/model
  summaries, Temporal correlations, live history handoff, reconnect, multiple
  viewers, and slow-reader isolation using existing regression tests.
- Validate OpenAPI and generation, run appropriate Go/unit/database/integration
  checks, and validate both development and CI Compose configurations. Verify
  fresh installation and existing-data upgrades for any new migration.

## Delivery scope

The first implementation covers terminal archive removal, independent process
logging, HTTP content upload/delivery, report publication, private recovery
storage, and deployment isolation. Keep existing provider interpretation and
history semantics while making those changes.

The following change defines and implements stronger common payload schemas.
Broker adoption, transform-on-read, removal of generations/reprocessing, reduced
Temporal history coverage, a frontend, and additional provider adapters are
outside this change.
