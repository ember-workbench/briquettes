# Persisted Plans and Run API Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans for native execution, or superpowers:subagent-driven-development if the user chooses delegated execution. Track steps with checkboxes.

**Goal:** Clean the current run API and save the plan behind each new run without building a dispatch subsystem.

**Architecture:** Extend the existing submission service to save a plan and frozen run transactionally, then call the current synchronous Temporal start operation. Reuse current history reads and output SSE; move current UI state interpretation into the backend.

**Tech Stack:** Existing Go/net/http, PostgreSQL/pgx, golang-migrate, pinned oapi-codegen, Temporal SDK, browser ES modules and current tests.

**Spec:** docs/superpowers/specs/2026-10-27-run-api-cleanup-design.md.

## Global Constraints

- Greenfield replacement: no compatibility aliases, old/new serializers or historical-data support layers. Reset old application execution/history records; every new run has a required plan link. No fabricated plans or nullable legacy exceptions.
- Keep applied migrations immutable; use ordered SQL up/down migrations and pgx.StrictNamedArgs.
- Keep the application run ID as Temporal's Workflow ID. No extra ID/mapping for the engine.
- Save supplied values on plans and frozen resolved values on runs. Submission requires the existing database independently of the capture token.
- Start synchronously; 202 follows confirmed engine acceptance. Uncertain/failed starts retain work for explicit same-ID retry, not automatic dispatch.
- No dispatcher, leases, background retry policies, parallel submission store, observation framework or live queries per list item.
- No plan UI, new lifecycle controls, event-driven run-state store or SSE state notifications. Keep current output SSE.
- Contract first, generated code unedited, existing validation/body bounds/context propagation retained. Read AGENTS.md.
- SDK A2A Tasks, provider Run IDs and third-party CI jobs are not application terminology to rename mechanically.

## Review Focus

1. Failed persistence must never start execution (Task 2).
2. Concurrent submission/retry after lost acknowledgement or changed configuration must reuse one plan/run and original snapshot (Task 2).
3. A saved run must be readable before history observes it, without a parallel run store (Task 2).
4. Engine unavailability and technical completion must not fabricate success or erase a failed business outcome (Task 3).
5. Replay/reconnect/run switching must keep output attached to the original visit/session (Tasks 3–4).

## Files and responsibilities

- Contract: api/openapi.yaml, generated pkg/factoryapi/api.gen.go, handwritten pkg/factoryapi/routes.go.
- Existing service/transport: rename internal/api/jobs.go to runs.go; adapt submission.go, messages.go, rest.go, wire.go, history.go, history_wire.go, http.go and a2a.go. Service behavior remains separate from handler translation. Add focused files/interfaces only when needed, not a new adapter/service package tree by default.
- Persistence: add internal/history/postgres/plans.go to the existing service-database repository; a shared plan model in internal/execution/plan.go; existing run queries/ingestion/projection writes where plan metadata must survive updates.
- Schema: db/migrations/000005_plans_and_runs.up.sql and .down.sql; internal/migrations/schema.go and tests.
- Composition/clients: cmd/api/{main,database,history}.go, cmd/submit/* and affected artifact/capture/logging producers.
- Dashboard: existing app, state, render, agent-tabs and submission modules/tests. Touch routes/output only for renamed contracts/correlation.
- Existing history record/transport/query modules, integration fixtures and current documentation as required. Keep collection and output transport mechanisms.

## Task 1: Replace job terminology and clean the existing run contract

**Interfaces:** POST /api/runs submits; GET /api/runs lists; GET /api/runs/{id} reads. Related history/event/artifact/cancel paths use runs. Artifact upload is POST /api/runs/{id}/artifacts, with worker authentication; no separate internal run namespace. List/detail/history share a Run summary schema. Keep useful current fields consistently named; do not redesign every response/error envelope.

**Files:** Contract, API, consumers/producers, dashboard paths and affected existing tests listed above.

- [x] Add/update TestRunContract and route/client tests. Assert /api/runs exists, /api/jobs is absent, operation/schema names use Run, list/detail reference the shared summary, and temporal_ui is absent. Core assertions:
  ```go
  require.NotNil(t, spec.Paths.Value("/api/runs"))
  require.Nil(t, spec.Paths.Value("/api/jobs"))
  require.Equal(t, "SubmitRun", spec.Paths.Value("/api/runs").Post.OperationID)
  ```
- [x] Run go test ./pkg/factoryapi ./internal/api ./cmd/submit; confirm failures against the old contract.
- [x] Update OpenAPI first: rename application paths/fields/operations/schemas; group repositories, workflows, runs, artifacts, service and internal operations consistently; describe summary/history/events/stream purposes; normalize YAML and remove stale draft wording and temporal_ui. Keep current request validation and size bounds. Event ingestion uses POST /api/events, IngestEvents, an events batch and event_ids receipt.
- [x] Run go generate ./api; update consumers and existing service names directly. Share Run summary conversion and explicitly map current state values, including timed_out, while preserving business outcomes separately. Remove old paths rather than wrapping them.
- [x] Rename application identity through current workers/capture/artifact clients where their wire contract changes. Preserve actual ID values. Coordinate physical storage/serialized metadata renames with the migration in Task 2; do not change SQL names ahead of their schema. Do not add compatibility formats or mechanically rewrite original provider payload bytes.
- [x] Run affected Go packages and node --test internal/dashboard/*.test.mjs; complete adaptations so this increment builds and current behavior works. Commit: refactor(api): align workflow execution terminology around runs.

## Task 2: Save plans before starting runs

**Interfaces:** Add execution.Plan with ID, RepositoryID, Workflow string fields and Inputs map[string]string. The existing repository gains:

  ```go
  SavePlanAndRun(context.Context, execution.Plan, definition.Execution, time.Duration) (SavedRun, error)
  Submission(context.Context, string) (SavedRun, error)
  ConfirmStart(context.Context, string) error
  ```

SavedRun contains the plan, frozen snapshot, effective timeout and optional start-confirmation timestamp. Repository methods own SQL transactions; the service chooses save/start order. Confirmation records acceptance, not a second execution-state machine.

**Files:** New model/repository/migration; existing submission service, run queries and history writes; composition and clients/tests.

- [x] Add TestSavePlanAndRunAtomic, TestSubmitDoesNotStartAfterSaveFailure, TestSubmitRetryUsesSavedSnapshot, and concurrent duplicate coverage. Assert:
  ```go
  require.Equal(t, 1, planCount)
  require.Equal(t, 1, runCount)
  require.Equal(t, original.Plan.ID, retried.Plan.ID)
  require.Equal(t, original.Snapshot, retried.Snapshot)
  require.Equal(t, 0, engineCallsAfterSaveFailure)
  ```
- [x] Run focused tests and confirm the missing save/order behavior fails.
- [x] Add plans and extend the existing run row with plan linkage, frozen submission/timeout and start confirmation. Save plan/run in one transaction using current listing cursor allocation. A concurrent create returns the winning saved record without orphan plans. Later ingestion preserves saved plan/snapshot metadata. No run_submissions table, dispatch columns or query-time merging of duplicate run stores.
- [x] Add migration 5 and bump the schema constant. Explicitly reset old application run/history data, add plan storage and a required plan foreign key, and rename storage identifiers coherently. Do not edit migrations 1–4. Reset the collector's capture boundary so old Temporal executions are not reimported. Change intake/collection paths that currently create missing run rows: require an existing application run created with a plan instead. Reject stale producer records for unknown runs; do not invent plans. Check fresh install, expected empty execution data on upgrade, required plan linkage and schema down; down does not recover deleted data. Do not wipe Temporal persistence or unrelated databases.
- [x] Make the reset an explicit, transactionally scoped list of application execution/history tables. Preserve schema_migrations and history_publication; deliberately reset collection discovery. Do not truncate the whole database or use broad TRUNCATE CASCADE. Add primary keys for plans/runs, a NOT NULL run.plan_id foreign key and its index, and retain relational run/source foreign keys, uniqueness and valid-state/positive-value checks. Do not make plan_id unique or add cascading deletion rules. Add repository tests proving the database rejects a missing/orphan plan link, orphan history records and invalid constrained values; multiple runs may reference one plan.
- [x] Update OpenAPI before implementation: successful submission includes run_id, plan_id and status_url; run summaries expose their plan link. Errors after saving include those identities/URL so callers can retry the same work; otherwise retain the current error shape. Regenerate and adapt REST/CLI/A2A.
- [x] Implement synchronous save/start: look up existing identity before resolving the catalog. Reuse confirmed work; retry unconfirmed work with its saved snapshot/timeout. For new work validate/resolve, save, then call the current engine start. Existing duplicate Workflow ID handling recovers lost acknowledgement. Record confirmation without overwriting concurrently collected terminal facts.
- [x] On failed/uncertain start retain saved work and return its identity with the error. No background retry and no eventual-start promise. Keep current client retry identity. Plan inputs remain supplied values, distinct from resolved run inputs/defaults/settings.
- [x] Wire the existing database independently of history capture authentication. No stateless submission fallback. Make saved runs Get/List-visible before collection, honestly queued/unknown-start rather than running/success. Existing cancel behavior stays a synchronous engine operation; no dispatch cancellation state machine.
- [x] Run repository/service/transport tests, including pre-history reads, missing capture token, changed config, concurrent duplicates and lost acceptance reply. Commit: feat(plans): save workflow inputs before starting runs.

## Task 3: Move current run presentation decisions behind the API

**Interfaces:** Keep existing run service/history query seams. Add operation, optional phase and computed visit state to normal history presentation. Detail composes current live reads with recorded facts; lists read recorded state. Both use the same Run schema/state mapping. No Observation schema or live-list fan-out.

**Files:** Existing API run/history service/wire files; a focused internal/api/run_presentation.go if useful; dashboard app/render/agent-tabs and tests.

- [x] Add backend tests for unavailable live detail retaining known facts, no fabricated terminal state, and agent visit status across session/attempt/phase transitions. Include completed CI inspection with business outcome failed. Assert listing does not query Temporal per item and keeps its existing pagination/status-filter behavior.
- [x] Add dashboard tests named agent tabs use supplied application state and output remains scoped to the selected visit. Use application-shaped fixtures:
  ```js
  assert.equal(tabs[0].state, "running");
  assert.equal(tabs[0].label, "implement-1");
  assert.equal(eventMatchesTab(otherVisitEvent, tabs[0]), false);
  ```
- [x] Run focused Go/Node tests; confirm the new expectations fail before implementation.
- [x] Update OpenAPI, regenerate, and move current browser session/attempt precedence into backend presentation. Derive operation/phase with frozen definition/current helpers; preserve journey order and session identity; never invent unobserved visits. Delete normal UI checks for ImplementV1, ReviewV1 and ReportV1.
- [x] Move live-versus-recorded summary fallback into the current service. Reuse bounded detail queries. Keep database listing and documented last-recorded-state semantics; no per-row engine queries, scan-until-budget pagination, new filters or observation cache. Map normal errors into application wording; SDK detail stays diagnostic.
- [x] Render returned summary/visit state directly. Keep output paging/replay/EventSource/cursor behavior and current navigation/Run action. No plan screen or state-change SSE. Expose pending_operations with workflow step/operation/phase and application state. Remove scheduler activity IDs/types and provider coordinates from normal execution/attempt schemas. Original source metadata stays opaque diagnostics, not engine-shaped public schemas.
- [x] Run go test ./internal/api ./internal/history/... and node --test internal/dashboard/*.test.mjs. Verify running/completed/failed views, reload, phase retries and correlated output. Commit: refactor(dashboard): consume application run presentation.

## Task 4: Verify the increment and update current documentation

**Files:** Existing integration tests/fixtures, README/current workflow/history/dashboard docs, dated verification record.

- [x] Add one end-to-end scenario: submit, inspect saved plan/run, retry the same ID after failed/lost start response, and observe one execution with original values. Extend current fixtures, not a dispatch/restart harness.
- [x] Reuse existing replay/reconnect/isolation tests with updated names. Add regressions only for moved behavior or changed correlation; do not duplicate existing coverage.
- [x] Document workflow/plan/run, saved versus frozen values, synchronous save/start/errors, PostgreSQL requirement and new paths. Explain the intentional application-history reset and producer/collector cutover: stop old API/workers, drain or discard old pending intake, apply migration, then start the new stack. Do not clear worker source/artifact directories as incidental cleanup. Explain explicit same-ID retry for saved-but-not-started work. Add a superseding terminology note to the older task-workspace proposal; draft UI, automatic recovery and projection/SSE work remain separate.
- [x] Run go generate ./api twice and confirm the second run changes nothing. Run git diff --check, node --test internal/dashboard/*.test.mjs, scripts/ci-go.sh test, scripts/ci-go.sh race, scripts/ci-go.sh vet, and scripts/ci-integration.sh. Record actual results using existing isolated script resources.
- [x] Inspect run creation/list/detail, failed-start retry and saved/live output in the dashboard. Search active application routes/clients for obsolete job names and normal rendering for engine dependencies. Report any data limitation concretely rather than hiding it with compatibility code.
- [x] Commit: test(runs): verify saved plans and cleaned run contract.

## Self-review and handoff

Four increments cover contract cleanup, saved preparation, synchronous retriable
submission, current state presentation and verification. Each increment builds
and passes its relevant tests; no deliberately uncompilable intermediate commits.
All five Review Focus cases are covered in their owning tasks. Old application
execution data is intentionally reset; no legacy plan-less run support or
historical backfill. No new generic execution or observation infrastructure.

Recommend native execution on feat/persisted-plans-run-api with one final
independent review. Implementation and verification are complete. Automatic dispatch and
Temporal-driven projection/SSE are deferred.
