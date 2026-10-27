# Persisted plans and run API cleanup

Status: direction agreed on 2026-10-27; simplified after the user's scope review.

## Purpose and terminology

Make the existing API and dashboard use our concepts consistently and save the
preparation behind each new run:

- Workflow: the configured process and its input declarations.
- Plan: the selected repository, workflow and supplied input values.
- Run: execution with frozen resolved workflow configuration and inputs.
- Task title/description: software-change inputs, not mandatory plan fields.

This is greenfield work. Replace application job names directly. No aliases,
old/new serializers, historical snapshot support, or storage mappings solely for
data compatibility. Start with fresh application execution data: old run/history
records do not have plans and are not carried forward or backfilled. Every run
in the new application model has a real plan; plan linkage is required. Applied
migrations stay immutable.

## Approach

Extend the current service and database; keep the current synchronous start
operation. Add plans and link them to the existing run record. Do not create a
second run/submission store.

A rename alone leaves presentation leaking engine concepts. A reliable dispatch
system adds workers, leases, retry policy and new acceptance semantics. The chosen
increment is between these: clean the contract, save plans, start synchronously,
and move existing UI state decisions into the backend.

## Save and start

The current Run action remains one request through the shared REST/CLI/A2A service:

1. Generate/validate the application run ID and look up an existing submission.
2. For new work, validate and resolve the workflow; transactionally save its plan
   and frozen run, including the effective execution timeout.
3. Start Temporal on the request path using the saved snapshot and our run ID.
4. Record confirmed start acceptance and return 202 with run ID, plan ID and URL.

Confirmed duplicates return the same saved identities. Unconfirmed duplicates
retry start with the original saved inputs/configuration, not current defaults.
Concurrent requests use one saved plan/run; the existing duplicate Workflow ID
handling prevents another execution. A lost reply is recoverable by resubmitting
that same identity. Start confirmation is one submission fact, not an additional
execution-state machine.

If start fails or its acceptance is uncertain, retain the saved work and return
an error carrying the run/plan IDs and status URL. The run is readable before
history collection observes it. Do not claim it is running or successfully done
without evidence. There is no unattended retry: saved-but-not-started work needs
an explicit same-ID resubmission. API restart alone does not start it. That is a
deliberate first-version limitation, not a promised queue.

Submission requires PostgreSQL, independently of history capture authentication.
No stateless fallback. The plan stores supplied values and the run stores resolved
values; later plan edits must never mutate an existing run. This version adds no
plan editing/listing screen or start-existing-plan endpoint. Future runs may
reference the same plan; do not impose a permanent one-run-per-plan constraint.

## Contract and UI

- Rename jobs to runs in application routes, fields, schemas, operations and
  consumers. Keep our ID as Temporal's Workflow ID; no extra engine ID mapping.
- Share one Run summary schema across list/detail and history's run summary:
  identity, plan link, repository/workflow, state, available timestamps, progress
  and results. Keep fields that serve the current UI, not speculative envelopes.
- Explicitly map engine statuses and errors to application meanings. Keep business
  outcomes separate from technical execution completion.
- Keep lists database-backed with current pagination/status filters. Do not query
  Temporal per list row. Detail may be fresher through the current live query;
  the backend owns fallback to recorded facts. Document the list as recorded
  state rather than promise an atomic live snapshot.
- Worker artifact upload is POST /api/runs/{id}/artifacts, authenticated with
  the service token; there is no separate internal run resource.
- History supplies visits, attempts and sessions. Add operation/phase and computed
  visit state where they replace the UI's activity-name and session-state checks.
  Move the current logic; do not build a generic state framework.
- Retain output events, replay and SSE. Normal rendering must not interpret
  Temporal identifiers/activity names. Explicit diagnostic source inspection may
  still show opaque original-provider data. Normal history exposes pending
  operations and attempts, without scheduler activity IDs/types or provider
  execution coordinates. Event ingestion is POST /api/events with an events
  batch and event_ids receipt.
- Normalize/group OpenAPI, clarify endpoint purposes, remove stale draft language
  and remove temporal_ui from service information. Define contract changes before
  implementation and regenerate with the pinned tooling.

Reuse current module boundaries. HTTP handlers translate transport, the service
coordinates behavior, and the repository owns SQL/transactions. Add a narrow
interface/file when it serves a concrete responsibility; no package tree designed
for hypothetical future backends.

## Database integrity and reset boundary

The one-time reset truncates the application's execution/history tables in an
explicit transaction, not the database itself. Preserve schema_migrations and
history_publication so migration tracking and published cursor values are not
reused. Reset collector discovery deliberately; do not use an unqualified
TRUNCATE CASCADE that could erase unrelated tables. List affected tables explicitly.

Plans and runs have primary keys. Each run has a NOT NULL plan_id foreign key;
it is not unique, so a plan may later have multiple runs. Existing execution,
visit, attempt, session and source/event tables retain or gain foreign keys to
their owning run and source records where those relationships are relational.
Retain existing uniqueness and positive-sequence/attempt checks, and constrain
application state to its defined values. Put an index on run.plan_id. Use ordinary
foreign-key deletion protection; no new cascading deletion behavior is needed.
Tests must demonstrate database rejection of orphan runs/history and invalid
required values, not just application-level validation. The explicitly planned
history reset does not weaken these constraints.

## Deferred work

No dispatcher/leases/background start recovery, new lifecycle actions, plan UI,
scheduling, raw-event redesign, authoritative event-driven state store or SSE
state-change notifications. Keep existing cancellation rather than introducing
rules for an unimplemented pending-dispatch system. Saved-but-not-started targets
must be reported honestly through existing error handling.

## Verification

Check the renamed contract and generation; save/start ordering; rollback;
duplicate/concurrent submission; same-ID retry after uncertain acceptance and
changed configuration; supplied versus resolved inputs; pre-history visibility;
existing listing pagination; unavailable live detail; operation/visit state; and
saved/live output correlation through reload/reconnect and run switching.

Use normal fresh-schema/up/down checks. Migration 5 explicitly resets old
application execution/history data and establishes a new collection boundary so
the collector does not recreate plan-less runs from old Temporal executions.
Stop old producers and drain or discard their pending history intake at cutover;
do not fabricate plans for old executions. Prefer refusing intake for unknown
application run IDs over automatically creating plan-less run records.
This is an application-data reset, not deletion of Temporal's server persistence
or unrelated databases. Its data loss is irreversible; a down migration restores
schema shape, not discarded history. No actual data is removed during planning.
