# Basic live dashboard

## Purpose and scope

Provide a formal place to observe Briquettes: choose a repository, browse
its running and past jobs, and open a run to watch agent output as events arrive.
The initial dashboard is read-only. It is a foundation for later management
features, not a job submission or interactive shell interface.

Serve a single page at `/` from the existing Go API; retain `/dashboard` as a
compatible alias and asset prefix. Use embedded HTML,
CSS and JavaScript with no frontend build, external CDN or new runtime service.
Move JSON service information to `/api/service-info`. Repositories come
from recorded jobs; there is no registration or GitHub repository discovery.

## Existing capabilities

The API already provides repository-filtered job lists, Temporal-backed job
status, recorded execution history, cursor-paged events, resumable SSE, source
records and artifact downloads. The history collector records Temporal activity
facts and pending activity snapshots. Reuse these services and persistence.

New sessions publish structured agent events rather than continuous raw terminal
chunks. The dashboard displays messages and tool activity when published; it does
not promise token-level text or output from a command before its provider emits
it. Codex and mock capture are supported. Claude live capture remains deferred;
the page must not imply that silence means the agent has stopped.

## Page and navigation

Use the approved dark Night console design from
`output/dashboard-prototype.html?variant=A` as the visual direction. On desktop,
fit the application shell to the viewport, keep navigation and run details
visible, and give the run list and output panel independent scrolling. On small
screens, stack sections and allow page scrolling without horizontal overflow.
Live output follows the bottom only while the reader is already at the bottom;
scrolling upward pauses following until Jump to latest is used.

Use a repository selector, a run list, and a selected-run detail area. The run
list shows job ID, workflow name, state and start time where available. Show
running jobs first, then most recently started jobs, with a stable job-ID tie
breaker. Missing timestamps display as unknown.

The detail header shows repository, workflow, job ID, execution state, current
step, worker and visit when available. Below it, show an observed step/visit
timeline and a large terminal/chat-style output panel. A job is a submitted run;
its workflow name identifies the repository-owned definition. Where history
contains multiple scheduler executions, label them explicitly.

Store the selected repository and job in URL query parameters. Reload restores
selection. Missing jobs produce a visible not-found state. Repository changes
clear an incompatible selection. Close the old SSE connection and cancel or
ignore outstanding requests when changing jobs, so output cannot mix runs.

## Discovery and API additions

Add public `GET /api/repositories?cursor=...&limit=...` with a generated
`ListRepositories` operation. Return `items` containing repository URL strings
and `next_cursor`. Query distinct nonempty repository values from recorded jobs,
ordered lexically, using an exclusive repository-string cursor. Use the existing
history default and maximum page sizes, and reject repository cursors longer
than 4,096 bytes using a history-owned named constant. The picker loads pages as needed and offers
an explicit way to load more repositories.

Extend the existing `RecordedJob` response with optional `started_at` and
`closed_at`, derived from persisted execution metadata. Do not fetch Temporal
separately for each list entry. No schema migration is required if the existing
execution metadata supplies these values.

Keep the current ascending recorded-cursor job pagination contract. The page
loads job pages incrementally and sorts the loaded entries for display. Show a
loading indicator while scanning, retain a Load more control, and label a
partial list as partial. Reaching the final page establishes that all currently
recorded jobs have been loaded. Do not claim that a partial list contains the
globally newest runs. Refresh loaded entries by re-reading their pages; a cursor
for new insertions alone cannot discover state changes on existing jobs.

Define REST additions and public security overrides in `api/openapi.yaml` first,
then regenerate the pinned Go types, routing and clients. Keep generated output
unedited. Query services own validation and application behavior; history
repositories own SQL and narrow query interfaces. Use named SQL parameters.

## Live output

Open one native browser `EventSource` for the selected job using
`/api/jobs/{id}/events/stream`. Start without a cursor to replay saved events and
continue following. Listen for the named `history` event. Use SSE IDs for resume;
retain a cursor when explicitly reopening the same job. Never convert cursors
to JavaScript numbers, since they can exceed safe integer precision.

Render messages, reasoning when present, commands, command output, file changes,
tool calls, lifecycle facts and errors. Unknown types remain inspectable through
an expandable JSON entry. Group entries by step, visit and session. Started,
updated and completed events for the same provider item update one entry within
that session. Replayed event IDs do not create duplicates; a newer generation
replaces the displayed interpretation of an existing event.

Show connecting, connected and reconnecting states. Auto-scroll only while the
viewer is at the bottom; provide Jump to latest after scrolling upward. Bound
the rendered event window to 2,000 events, with a visible notice when earlier
entries are omitted and a reload-from-start action. This action replays the
stream and retains the same bounded window; original records remain available
for inspection. Render all provider and repository content as text, never HTML.

Events that reference an oversized original show an inspect-source action. Fetch
source details only on demand. Link to artifact downloads instead of buffering
arbitrarily large artifacts in the browser. Preserve readable errors when source
content is unavailable or unsupported.

## Workflow state

Use `/api/jobs/{id}` for current Temporal-backed state and execution progress. Use
`/api/jobs/{id}/history` for visits, attempts, sessions, pending activity snapshots and
collection completeness. Poll selected-run status/history and the run list every
5 seconds while visible; refresh immediately on return to the page. Continue SSE
while the selected job is open, including after workflow completion, because
output processing and collection may still be catching up.

Show an observed execution timeline rather than a full configured graph. Include
completed/current/failed visits, activity attempts and durable timer events where
available. Do not infer that an unseen step was skipped, or that process exit or
answer acceptance means Temporal activity completion. Label pending activities
as snapshots with their observation times. Show collecting, unavailable,
unsupported and capture-degraded states explicitly. If Temporal is unavailable,
keep recorded history visible and mark live status unavailable.

## Public viewing and protected writes

Allow unauthenticated GET reads for `/api/repositories`, `/api/jobs`, `/api/jobs/{id}`,
`/api/jobs/{id}/history`, `/api/jobs/{id}/events`, `/api/jobs/{id}/events/stream`,
`/api/jobs/{id}/source-records/{record}`, and
`/api/jobs/{id}/artifacts/{artifact_id}`, plus dashboard assets. Support HEAD only
where the corresponding existing handler supports it. Use explicit route/method
classification; do not make all GET requests public by prefix.

Keep submission, cancellation, A2A, history ingestion and artifact uploads
authenticated. Preserve API token configuration and worker credentials: public
viewing does not mean removing `API_TOKEN`, which currently enables history
startup alongside the database. Browser code contains no service credential.

Anyone able to reach the public reads can inspect prompts, output, original
records and artifacts. This exposure is intentional for this version. No CORS
changes are necessary because the API serves the dashboard at the same origin.

## Failure behavior and validation

Show distinct empty, loading, not-found, unavailable and disconnected states.
Missing history configuration produces an explanatory page state, not an empty
successful result. Render the dashboard even when backend dependencies fail.

Verify repository pagination and job timestamp projection against PostgreSQL;
validate generated wire responses and reproducible generation. Update auth
contract tests to prove public reads work without a token while every mutation
remains protected, including malformed and lookalike routes. Exercise browser
replay, reconnect without duplicates, switching jobs during requests, scroll
behavior, bounded rendering, unsafe text, unknown event types, unavailable
Temporal, partial lists and final output arriving after workflow completion.

## Deferred work

Job submission/cancellation controls, repository registration, interactive stdin,
raw terminal streaming, Claude capture, full workflow graphs, authentication UI,
and a frontend framework are outside this first version.

## API namespace follow-up

All REST operations, SSE, artifact reads/uploads, worker ingestion and A2A live
under `/api/*`, including `/api/service-info`, `/api/jobs`, `/api/repositories`
and `/api/a2a`. Generated operation paths include the prefix; client/worker base
URLs remain service origins. Root `/` remains the dashboard. Standard agent
card discovery stays at `/.well-known/agent-card.json`. Keep only `/health` as an
unprefixed compatibility alias for existing Kubernetes probes; new Compose probes
use `/api/health`. No other old API aliases are registered. Update clients and
workers with the API release. Internal ingestion/upload paths still require the
service credential; their names do not establish a network boundary.
