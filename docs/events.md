# Execution events

The API retains immutable worker/agent originals and Temporal observations,
normalizes them, and serves execution state and agent output to the dashboard.
Only the API connects to application PostgreSQL. Package ownership and transaction
boundaries are covered in [architecture](how-it-works.md#events-and-presentation).

## Configuration

`DATABASE_URL` is required by the API. Apply migrations explicitly before
startup; see [storage and recovery](operations/storage-and-recovery.md) for
database setup and backup boundaries.

`API_TOKEN` protects ingestion, cancellation, A2A and artifact publication.
Workers use `API_SERVICE_URL` and `API_SERVICE_TOKEN`; the token must match
`API_TOKEN`. Workers have no database credentials. With no configured API token,
public submission/read routes and the dashboard remain available, protected
operations return 503, and API event collection is disabled. A worker needs both
service settings for capture and report publication. Report execution fails
before model launch if its content publisher is absent.

Execution lists, detail, agent/worker events, source inspection and artifact
downloads are public reads. Anyone who can reach these routes can inspect
prompts, output and artifacts. Unknown or wrong credentials return 401 on
protected routes, with a Bearer challenge.

## Identity and contracts

`execution_id` identifies an accepted application execution. `step_id`
identifies a configured workflow step; the visit number counts entries into that
step. A visit has one opaque, persisted `id` in `step_visits`. Retries stay
under the same visit; a later graph entry is another visit. Attempts, sessions,
events and source inspection use the stored `visit_id` relationship.

Candidate keys may be derived during initial persistence. Once stored, the
canonical key is authoritative: read models and HTTP/SSE serialization never
reconstruct it. Captured observations establish durable placeholder rows before
collected activity history arrives. Live progress can select an existing row but
cannot invent a response-only visit. Relationships remain readable from the
application database after Temporal's upstream history expires.

Collected `temporal_execution_id` and raw SDK references remain internal
correlation metadata. Worker ingestion keeps its version-2 source envelope;
source `visit_id` is stored separately so original content remains immutable.
Browser source responses use a separate contract without Temporal references.
Final workflow results contain `visits`.

Session `capture_status` is `capturing`, `complete` or `incomplete`. It
describes capture evidence independently of the agent session's lifecycle state.
Execution `observation_status` reports overall observation completeness;
internal collector errors and accepted execution configuration are not browser
payloads.

Each configured step maps to one business activity, with direct registered
completion metadata. Preparation, agent, commit and push visits remain distinct.
A successful workspace activity completes its business attempt; its visit waits
for manager Save to succeed. Report completion includes publication; PR and CI
use their own validated results. A pending CI result retains the same visit for
configured polling. Accepted native output alone is not an activity completion.

Native Temporal session creation/completion activities remain retained originals
for collection and diagnostics, but create no normalized business events,
visits, attempts or pending operations. Session infrastructure is filtered
before its non-business payload is decoded as a workflow invocation. Workspace
identity, Setup and Cleanup activities likewise add no business attempts or
visits. Successful Save updates the existing visit using the business result;
Save retries do not create additional business attempts. A failed business
activity remains failed even if collecting its files succeeds.

Each activity attempt has its own capture session even when native agent history
is retained. Native conversation identity is additional correlation, not a
replacement for visit/attempt/capture IDs. Capture uses the selected activity's
harness protocol, installed CLI version and model. Sharing an agent definition,
harness configuration or workspace does not merge capture records.

## Reading events

The [OpenAPI contract](../api/openapi.yaml) defines these routes and generates
the Go client and server wire types:

- `GET /api/repositories` and `GET /api/repositories/{id}/workflows`: configured
catalog entries, including repositories without executions.
- `GET /api/executions`: saved application executions, with repository/status filters.
- `GET /api/executions/{id}`: saved execution with a current engine observation
when available; retained facts remain readable when that observation is
unavailable.
- `GET /api/executions/{id}/detail`: application execution state, ordered persisted
visits, attempts, sessions, pending operations, current visit and observation
status.
- `GET /api/executions/{id}/events`: cursor-paged agent/worker output, with optional
session, attempt, source and event-type filters. Temporal history is excluded.
- `GET /api/executions/{id}/events/stream`: one SSE connection multiplexes
`execution-state` snapshots and `agent-output` events. Every connection starts
with a fresh application snapshot; changed snapshots are coalesced during
backend polling. State frames have no `id` and never advance the output cursor.
Output frames set `id` to their publication cursor. Resume output strictly after
`Last-Event-ID`, or the `cursor` parameter when the header is absent.
- `GET /api/executions/{id}/source-records/{record}`: agent/worker original bytes
or an artifact reference, stored visit correlation and processing state. Engine
originals are not exposed through this route.
- `GET /api/executions/{id}/artifacts/{artifact}`: streamed original/report bytes.

Publication cursors describe feed order. They do not determine the chronology of
visits; see [ordering](#ordering). Retained source bytes support later
reinterpretation without pretending that an unsupported native format was
decoded. Requested model identity and observed model identity are recorded
separately. Unknown usage or model information remains unknown.

## Reprocessing

`events-reprocess --record <id>` queues one retained source for
reinterpretation; `events-reprocess --all` queues all. This explicit maintenance
command uses the API database configuration and schema checks. It does not
create new originals. See [storage and
recovery](operations/storage-and-recovery.md) for backup boundaries.

## Ordering

The backend returns persisted application visits in occurrence order. The
frontend uses each visit's stored ID and the server's `current_visit_id`; it
does not group activity by Temporal execution or infer the current visit from
output.

The repository retains the workflow journey from selected normalized
observations. A completed workflow's result supplies its ordered `visits` array,
preserving the journey when individual activity records are missing. Otherwise,
the earliest selected activity event provides a visit's position through its
original source sequence. Internal provider start times keep observations from
separate instances ordered. Activity attempts follow their activity's occurrence
and numeric attempt number; visit 10 follows visit 9 where a numeric fallback is
needed.

Captured agent observations can establish persisted visits before activity
history arrives. The application read model merges their source capture
timestamps with normalized occurrence timestamps, following the stored
`visit_id` references. Visits without per-visit occurrence evidence retain the
repository's journey order. When no per-visit evidence exists, the workflow
result's order is preserved rather than replaced by a lexical step-name sort.

Only the selected processing generation contributes normalized evidence.
Ingestion order, publication cursors and the latest projection sequence do not
establish the workflow journey. Reprocessing can correct a provider source's
selected interpretation; its reference and selected events commit atomically.
Canonical persisted visit identities remain stable. Missing observations can
leave gaps: the backend does not invent visits or claim an unavailable
cross-step journey is known.

## Dashboard

In the local stack, open <http://localhost:8000/>; `/dashboard` is a compatible
alias and `/api/service-info` lists service endpoints. The API needs
`DATABASE_URL` and `API_TOKEN` for collection, and workers need their service
credentials for publication. The dashboard submits without an embedded token.

### Navigation

Select a repository in the navbar. Executions appear in the left sidebar, with
running executions first; the default selection is the newest start time,
regardless of state, after execution detail pages load. Repositories without
executions remain selectable. **New execution** opens the workflow-selection
dialog from either the sidebar or empty state; its fields follow the selected
template's input declarations.

URLs use `/repositories/<id>/executions[/<execution-id>]` and support refresh and
back/forward navigation. Desktop navigation and output scroll independently.
Agent output has chronological visit tabs such as `implement-1` and `review-1`;
retries share a tab. Mobile uses a visit selector above the terminal. The browser
session remembers each execution's selected tab and each tab's reading position.

### Activity and output

Workflow activity starts collapsed. Expand it to inspect observed visits,
operation attempts and pending operations, including repeated visits. The timeline
shows observed work; it does not draw future configured steps. Tabs and current
progress use persisted application visit IDs; [occurrence evidence](#ordering)
orders the journey.

State and output share one SSE connection. Visible pages also refresh over HTTP
every five seconds. Collection, processing and capture warnings remain visible
when evidence is incomplete; agent acceptance alone does not finish capture.
The collapsed execution-state JSON view shows the application projection without
accepted configuration or Temporal history. Source inspection exposes only
agent/worker originals.

Codex messages, command results, file changes and tool events appear when the
provider publishes them; Claude messages and tool calls/results use the same
normalized payloads and rendering. Output is not an interactive terminal or a
guarantee of token-by-token text.

Scrolling up pauses following; **Jump to latest** resumes it. The displayed window
retains 2,000 events and labels omitted earlier entries. **Jump to top** scrolls
to the first retained entry and pauses following without reloading output.
