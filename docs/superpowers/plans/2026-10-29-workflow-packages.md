# Cohesive Workflow Packages Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking. Do not begin production implementation until the user reviews this plan.

**Goal:** Give reusable workflow steps cohesive typed contracts and behavior, clarify lifecycle ownership, rename application runs to executions, and remove obsolete coupling and code.

**Architecture:** Keep API, orchestrator and worker processes. Composition roots register concrete steps; workflow resolution and orchestration consume their contracts. Agent/Git mechanics are separate from workflow-specific activity adapters; events use source adapters and explicit projections, with all application SQL owned by `api/database`.

**Tech Stack:** Existing Go module/toolchain, Temporal Go SDK, pgx, golang-migrate, OpenAPI/oapi-codegen, existing JavaScript dashboard and mock integration stack. No new runtime dependency is expected.

**Spec:** [Workflow packages design](../specs/2026-10-29-workflow-packages-design.md).

## Global constraints

- Preserve `orchestrator`, executable roles, current serial graph and bundled checkout → agent → commit → push behavior.
- Plans/executions live under `internal/workflows`; use execution terminology throughout application-owned contracts.
- No backward compatibility, forwarding packages, legacy decoders, old wire aliases or dual formats.
- No old-queue migration/cleanup work; user has no active workflows and deferred stale local state cleanup.
- Preserve named domain limits, strict decoding, cancellation/error classification, accepted-answer recovery and process shutdown ordering.
- API is the only DB-backed running service; migrate/reprocessing commands are explicit maintenance exceptions.
- Keep SQL migrations immutable; add ordered up/down migrations with named SQL parameters and `pgx.StrictNamedArgs`.
- Define REST changes in OpenAPI first; regenerate rather than editing generated files.
- Preserve provider-owned names such as Temporal Run IDs and GitHub workflow runs. No unrelated renames.

## Review focus

- Missing values versus explicit zero/null values must not evade typed step validation.
- Agent acceptance must not appear as step completion while commit/push is running or failed.
- A concurrent duplicate submission or uncertain Temporal start must not create another plan or attach the execution to a different plan.
- Activity cancellation/shutdown must stop subprocess writers before releasing leases or closing capture storage.
- Application execution IDs, Temporal execution correlation IDs and individual event IDs must remain distinct across API, SQL and UI.

## Implementation strategy and file ownership

These are dependency-ordered tasks, not independent parallel workstreams. Use a
semantic branch such as `refactor/workflow-packages`. Each task should finish with
focused tests and a reviewable Conventional Commit; do not merge partial contract
upgrades. Mechanical caller import updates belong to the move that requires them.
No temporary forwarding packages should remain between commits.

| Current files/packages | Target |
| --- | --- |
| `internal/process` | `pkg/process` |
| Reusable parts of `internal/gitops/{command,value_validation}.go` and Git calls | `pkg/git`; keep Briquettes-specific integration in `internal/gitops` |
| `internal/operations` shared envelope/bindings | `workflows/steps` protocol and `workflows/definition` binding interpretation |
| Agent-specific contracts/messages/prompts/activities | `workflows/steps/{implement,review,report}` |
| `internal/githubci`, `internal/githubpr` | `workflows/steps/githubci`, `workflows/steps/githubpr` |
| `internal/definition` graph/policies | `workflows/definition` |
| Catalog/factory loading/resolution | `workflows/catalog` |
| `internal/execution/plan.go` | `workflows/plans/plan.go` |
| Frozen/saved execution, progress/result and execution views | `workflows/executions` |
| `internal/orchestrator` | `workflows/orchestrator`, with concrete code-visit behavior owned by steps/private helper |
| `api.RunService` application behavior | `api/executions` |
| `internal/history` event behavior | `internal/events` |
| `internal/schedulerhistory` | `events/temporal`, without concrete-step decoding switches |
| `internal/history/postgres` | `api/database` |
| `internal/database`, `internal/migrations` | `api/database`, `api/database/migrations`; embedded SQL in `api/database/migrations/sql` |
| Worker lifecycle/registration wrappers in `cmd/worker` | `internal/worker` |
| Repository loader/path/instruction-file support | Delete, including obsolete DTO fields, constants and fixtures |

## Task 1: Extract standalone supporting mechanics

**Files:** Create `pkg/process/run.go`, `pkg/git/{client,command,validation}.go` and their tests. Modify `internal/gitops/{client,command,checkout,materialize,verify,commit,push,value_validation}.go`, `internal/harness`, and GitHub subprocess callers as needed. Remove `internal/process` after updating callers.

**Interfaces:**
- `process.Run(ctx context.Context, command *exec.Cmd) error` retains its existing behavior/signature at the new import path.
- `git.ValidBranch(string) bool` and `git.ValidCommit(string) bool` retain current Git-level semantics. `git.Client` accepts explicit environment/author settings and caller-owned working paths; its contextual command seam is `Command(ctx context.Context, directory string, args ...string) (string, error)`.
- Preserve typed `errors.As` access to Git subprocess exit errors; operational policy/default author and GitHub-only validation remain internal. Higher-level methods may wrap this seam for the concrete existing Git operations; do not add speculative commands.

- [x] Move the existing process cancellation/descendant tests and add `TestGitClientHasNoBriquettesDefaults`: supplied author/environment are respected, cancellation remains classified, Git validation accepts its existing object/ref shapes.
- [x] Run focused tests first; record the expected missing-package failures before implementing new seams.
- [x] Extract mechanics, update callers and constants, and keep checkout/publication/recovery state internal. Git command buffers must meet the design's bounded-output requirement; return useful truncated diagnostics without breaking commands that consume stdout as data.
- [x] Run `go test ./pkg/git ./pkg/process ./internal/gitops ./internal/harness`; preserve real-repository recovery tests. Verify the two public package dependency lists contain no `/internal/` imports.
- [x] Commit: `refactor(git): separate standalone mechanics from workflow recovery`.

## Task 2: Introduce typed step contracts and relocate workflow models

**Files:** Create `internal/workflows/steps/{contract,registry,identity,result}.go`, `workflows/definition/{model,bindings,validate,policy}.go`, `workflows/plans/plan.go`, `workflows/executions/{snapshot,saved,progress,result}.go`, and the consumer interface in `workflows/orchestrator/executor.go`. Redistribute old `definition`, `execution` and `operations` model callers/tests in this change. Remaining concrete behavior stays in its existing package until its owning extraction task; do not create forwarding packages to bridge moves.

**Interfaces:**
- `steps.Invocation` replaces the old shared invocation identity, using application `ExecutionID`. `steps.Result` contains `Outcome string` and `Exports map[string]json.RawMessage`.
- `steps.Binding` retains literal/from/default declarations; interpretation belongs to definition/orchestrator, not a concrete step.
- `steps.ValueType` exposes `Name() string` and `Validate(json.RawMessage) error`. Owners supply Git/check/artifact validation rather than a central kind switch.
- `steps.Contract` declares inputs, outputs, outcomes and worker/configuration requirements. Each input explicitly identifies type and required/optional status.
- `steps.Registry.Resolve(operation string, bindings map[string]steps.Binding)` selects one registered descriptor or returns an error. Descriptor selection preserves existing YAML literals; it contains no shared review/implementation/report enumeration.
- Each descriptor exposes `DecodeInput(inv steps.Invocation, fields map[string]json.RawMessage) (any, error)` and `DecodeResult(raw json.RawMessage) (steps.Result, error)`. Concrete implementations return their own typed input; `any` is limited to the Temporal call boundary.
- `executions.Snapshot` holds the graph, fixed inputs/workers, configuration provenance and resolved settings; `plans.Plan` holds saved intent. Frozen snapshot hashing remains owned by executions, preventing definition → executions → definition cycles.
- Define `orchestrator.StepExecutor`/`StepRequest` here for Task 3 to implement: `Execute(workflow.Context, StepRequest) (steps.Result, error)`. `StepRequest` carries invocation, decoded input, selected worker, effective policy and the frozen agent runtime where applicable. Forwarding settings is generic; interpreting them and populating a concrete activity input is the owning executor's responsibility.

- [x] Add `TestRegistryRejectsDuplicateSelection`, `TestUnknownStep`, `TestInputPresenceAndShape`, `TestNonReviewLimitDestination`, `TestNonCIPollOutcome` and `TestMissingEffectiveLimitDestination`. Assert missing/null/unknown/trailing values fail, absent required bindings fail, and literal outcomes are not inherited from review/CI.
- [x] Add a synthetic registered step with an unrelated outcome and typed input; it must validate bindings/routes without changes to common switches.
- [x] Move existing strict YAML/reference availability/dominator/default tests with their behavior. Keep limits at 16 KiB/input, 64 KiB/step result, 1 MiB/snapshot; retain other existing named bounds.
- [x] Implement descriptor-owned validation with narrow configuration hooks where needed. Configuration hooks validate/apply step-specific settings and instruction overrides; the catalog will call them without inspecting concrete operation names.
- [x] Update workspace/artifact identity consumers without importing frozen snapshots/catalogs. Keep receipt/lease keys and digest checks intact; any workflow-specific addressing remains at the owning adapter seam.
- [x] Run `go test ./internal/workflows/... ./internal/workspace ./internal/artifact` and affected current callers. Remove the obsolete model/envelope exports rather than leaving aliases.
- [x] Commit: `refactor(workflows): establish typed step and execution contracts`.

## Task 3: Give concrete steps ownership and simplify agent invocation

**Files:** Create `workflows/steps/{implement,review,report,githubci,githubpr}/{contract,input,result,activity}.go`; add agent-step `prompt.go` and owned JSON schemas. Refactor `internal/agent/{activity,messages,response}.go`, `internal/harness/{briquettes,mock}.go`, `cmd/worker/{config,register}.go`. Move tests with their owners. A private `workflows/steps/internal/codevisit` helper may own the existing publication sequence.

**Interfaces:**
- `agent.Request` carries resolved runtime, prompt, response schema, working directory and observer, with no workflow invocation or Temporal types. `agent.Executor.Invoke(context.Context, agent.Request) (string, error)` performs one fresh invocation; step-owned acceptance can be supplied through a callback if required for correctly ordered capture.
- Activity constructors receive an agent executor or GitHub/Git dependencies; executor instances never receive a step object. The activity owns lease, heartbeat, correlation, typed input validation and durable acceptance.
- `orchestrator.StepExecutor.Execute(workflow.Context, orchestrator.StepRequest) (steps.Result, error)` schedules the owning step. `StepRequest` contains invocation, decoded input, selected worker and effective policy. Concrete packages implement this implicitly; orchestrator does not import them.
- Step descriptors and executor registrations share the same selector. Reuse named activity wire constants at their owners. Git activities remain shared Briquettes integration.

- [x] Add contract tests per concrete step: review needs candidate, optional checks must match SHA and pass; changes requested needs feedback; report needs no checkout; CI and PR retain exact-candidate contracts.
- [x] Add prompt/schema tests proving each owner supplies its complete agent contract. A generic agent test invokes an unrelated supplied schema without role metadata.
- [x] Move existing checkout/agent/commit/push retry and accepted-answer recovery tests. Add `TestAcceptedAnswerSkipsNewAgentSession` and `TestUnacceptedRetryStartsFreshSession`.
- [x] Move review-only feedback validation and candidate/branch output construction out of shared result validation. Preserve publication after both review outcomes, including no-edit commits.
- [x] Remove shared role constants/selectors and business DTOs from agent/harness. Replace mock-only `Round`/`ResultContract` dispatch with explicit deterministic integration fixture behavior, retaining current mock scenarios.
- [x] Update worker composition to build concrete activities and supply registrations. Test that unsupported/duplicate capabilities fail explicitly.
- [x] Run `go test ./internal/agent ./internal/harness ./internal/gitops ./internal/workflows/... ./cmd/worker`. Agent must import neither workflows nor Temporal, directly or through new helper dependencies.
- [x] Commit: `refactor(steps): own prompts contracts and activity behavior`.

## Task 4: Separate catalog resolution from graph orchestration

**Files:** Move catalog files/read helpers to `workflows/catalog`; move generic orchestration to `workflows/orchestrator`. Modify `cmd/api`, `cmd/orchestrator`, `cmd/worker` configuration, workflow templates and tests. Delete old concrete dispatch/code-visit implementations after ownership moves.

**Interfaces:**
- `catalog.Load(configPath, templateDirectory string, registry *steps.Registry) (*Catalog, error)` consumes registered descriptors and returns the configured catalog; resolution produces `executions.Snapshot`.
- `Catalog.ResolveSubmission(executionID, repositoryID, workflowID string, inputs map[string]string) (executions.Snapshot, error)` retains submission input checks and repository associations.
- `orchestrator.New(registrations ...StepRegistration) (*Orchestrator, error)` builds an immutable executor registry. `StepRegistration` pairs a registered descriptor with its `StepExecutor`; `Orchestrator.Workflow(workflow.Context, executions.Snapshot) (executions.Result, error)` is registered by `cmd/orchestrator`.
- Graph execution owns visits, routing, polling, bindings and policy; concrete executors own their activity sequences. No I/O or mutable process configuration is read during workflow replay.

- [x] Move catalog tests, including strict reads/ConfigMap symlinks, repository association, workflow aliases, overrides, frozen settings and input defaults.
- [x] Add a non-agent registered step to exercise catalog resolution and orchestration without edits to either package.
- [x] Replace agent-name checks for workspace/setting eligibility and instructions with descriptor-owned configuration hooks. Keep repository injection as the explicit current deployment contract.
- [x] Preserve generic timers, cancellation, phase retries and visit limits; require effective `on_limit` in current fixtures/templates where missing.
- [x] Run `go test ./internal/workflows/... ./cmd/api ./cmd/orchestrator ./cmd/worker`.
- [x] Commit: `refactor(workflows): separate catalog and orchestration responsibilities`.

## Task 5: Extract the Temporal activity worker host

**Files:** Create `internal/worker/{lifecycle,registration,activity}.go` and tests; simplify `cmd/worker/{main,lifecycle,register}.go` and corresponding tests.

**Interfaces:**
- `worker.Host` receives Temporal queue/worker configuration and supplied typed activity registrations. `Start() error` starts polling; `Stop()` rejects admission, cancels/stops polling and joins admitted calls before returning.
- Common activity wrappers preserve concrete input/result types, invocation identity/revision guards, logging, cancellation and error classification. The registration seam accepts supplied behavior; it has no step-type switch.
- `cmd/worker` owns construction and shutdown of clients, capture sender/outbox and workspace manager after the host joins activity cleanup.

- [x] Move existing lifecycle/logging tests; add start failure, new-call rejection during shutdown and `TestHostJoinsBeforeDependentResourcesClose`.
- [x] Extract existing behavior, keeping the current concurrency/fencing assumptions. Do not introduce worker plugins or relocate step logic into the host.
- [x] Run `go test -race ./internal/worker ./cmd/worker`.
- [x] Commit: `refactor(worker): isolate activity hosting lifecycle`.

## Task 6: Make events independent of concrete steps and fix completion evidence

**Files:** Move history event code to `events`, source collection/normalization to `events/temporal`, wire conversion to `events/transport`. Modify `internal/api/run_presentation.go`, `cmd/api/history.go`, `internal/capture`, `internal/factoryclient`, dashboard activity presentation and tests. Move application execution view types to `workflows/executions`.

**Interfaces:**
- Events retain record/source/correlation/processing contracts and consumer-owned persistence interfaces. Event services receive dependencies; `cmd/api` owns their runtime.
- Temporal payload conversion returns common invocation identity plus raw JSON. Concrete typed codecs/phase metadata are supplied by owners only where required; generic collection does not import every concrete step.
- Execution projection consumes authoritative lifecycle/phase evidence and produces execution/visit observations. API query coordination composes these with execution submission facts.
- Record response receipt, answer acceptance and completed step as distinct facts. Completion must come from the owning step's actual completion boundary, not an agent response field or a successful intermediate activity.
- Each owning step declares its activity/phase-to-visit mapping and completion boundary (push for current implementation/review, report completion for report, inspect/create completion for CI/PR). Validate terminal activity results with owner-supplied pure rules before deriving completion; invalid or unavailable completion evidence cannot be guessed into success. Final workflow visit results remain authoritative. This changes projection interpretation, not the configured activity sequence, and adds no event bus or extra publication activity.

- [x] Add `TestUnknownActivityRemainsOpaque`, `TestPhaseMapsToLogicalVisit`, and a synthetic activity recording test without collector code edits.
- [x] Add `TestAcceptedReviewIsNotCompletedDuringPublication` and `TestPublicationFailureDoesNotShowCompletedVisit`; cover a currently running multi-phase execution, not just its terminal workflow result.
- [x] Remove activity-name lists and summary/commit-title/feedback completion heuristics from API/event code. Preserve source bytes, ordering, cursors, reprocessing and current-format outbox durability.
- [x] Keep execution models/queries out of a renamed event-owned `Run` type. Preserve event/projection atomic writes through the database implementation in the next task.
- [x] Run `go test ./internal/events/... ./internal/capture ./internal/factoryclient ./internal/api ./internal/workflows/executions` and affected dashboard tests.
- [x] Commit: `refactor(events): separate source records from execution projections`.

## Task 7: Consolidate API-owned persistence and execution application behavior

**Files:** Move persistence into `api/database/{plans,executions,events,collection,processing,queries}.go`; move connection setup/schema support and migrations to `api/database`/`api/database/migrations`. Move `api.RunService` submission/status/cancel behavior to `api/executions`. Update API handlers and maintenance commands.

**Interfaces:**
- `api/executions.Service` exposes context-aware `Submit`, `Status` and `Cancel`; HTTP and A2A translate into its domain request/result types. It does not return generated transport types or construct HTTP status URLs.
- Submission repository methods remain `Submission(ctx, id)`, `SavePlanAndExecution(ctx, plan, snapshot, timeout)` and `ConfirmStart(ctx, id)` with the moved domain types.
- `api/database` implements narrow event/execution repository interfaces, sharing one API-owned pool. One SQL transaction saves a plan/execution; one transaction commits a processed event batch and its projection/checkpoint changes.
- Temporal start uses the persisted snapshot/timeout and verifies plan identity on duplicates. Composition roots own clients/pool closure, and schema checks never apply migrations automatically.

- [x] Move DB tests and add assertions for duplicate concurrent saves, uncertain start recovery, no start on save failure, and mismatched plan rejection.
- [x] Preserve ingestion/projection ordering tests and DB atomicity under cancellation or a failed projection write.
- [x] Remove database access and Temporal coordination from transport handlers. Move auth-independent execution behavior without changing authorization requirements.
- [x] Run the affected database/service/API tests through the repository's Docker-backed `scripts/ci-go.sh test` when required by Testcontainers. Verify worker/orchestrator dependency graphs have no API service/database imports.
- [x] Commit: `refactor(api): own execution services and database persistence`.

## Task 8: Apply coordinated execution/event terminology and schema changes

**Files:** Update `api/openapi.yaml` before generated output, API/A2A handlers, `pkg/factoryapi`, `cmd/submit`, `factoryclient`, dashboard routes/output, logging/correlation keys, compose configuration, integration fixtures/scripts and current docs. Create `db/migrations/000006_execution_terminology.{up,down}.sql` if version 6 remains next; otherwise use the next available ordered number.

**Interfaces:**
- Application routes `/api/executions`, application identity `execution_id`, entity `Execution`; application event endpoints/types use events terminology.
- Collected Temporal entity uses `temporal_execution_id`/`temporal_executions`; raw Temporal Run IDs and individual record/event IDs remain distinct. Preserve SDK/provider-owned names and genuine GitHub workflow-run terminology.
- Maintenance command becomes `cmd/events-reprocess`. Application timeout environment variable becomes `EXECUTION_TIMEOUT`; do not duplicate run/execution terminology.
- New writes/readers target only the new format. Upgrade may discard incompatible application records if required; specify any such SQL explicitly in the migration and current upgrade documentation. No old queue/record decoder or reset tooling.

- [x] Change the OpenAPI source; run `go generate ./api`; add literal wire expectations for `/api/executions` and application/Temporal/event identity fields with no duplicate keys.
- [x] Rename the existing Temporal `executions` table before renaming application `runs` to `executions`. Rename associated foreign keys/columns/indexes/constraints consistently and retain event cursor monotonicity.
- [x] Add migration tests for fresh install, upgrade with existing rows and down/up schema behavior. Existing migrations must remain byte-for-byte unchanged.
- [x] Update all first-party callers/UI/logging and test templates together. Remove obsolete field fallbacks instead of adding aliases; distinguish verb `agent.run` from the application Run entity.
- [x] Run wire/API/client/dashboard tests and reproducible generation. Verify provider ID semantics in both raw records and rendered execution detail.
- [x] Commit: `refactor(executions): align application terminology and contracts`.

## Task 9: Delete superseded code and complete the acceptance audit

**Files:** Delete retired packages from the design checklist, repository-loader/path/instruction-file support, unused source metadata/computed defaults and their tests. Update current README/workflow/operations docs and scripts. Preserve historical design notes and existing SQL migrations.

- [x] Delete obsolete `WorkflowSource.Repository/BaseBranch/Commit`, unsupported `default_from`, `instruction_files`, `.midnight` fixtures, shared role DTOs/constants/selectors, and old forwarding wrappers if any were introduced inadvertently.
- [x] Inspect production, tests, fixture/demo scripts, dashboard and generated imports for all retired package paths. Review every retained `agent.run`, `pending`, `changes_requested`, `commit_message`, `run_id` occurrence for its actual owner; do not demand removal of valid domain/provider terms or historical records.
- [x] Verify adding the synthetic step requires only its package and executable registration. It must work through validation, binding, dispatch, event recording and execution presentation without shared business switches.
- [x] Run `node --test internal/dashboard/*.test.mjs`, artwork checks, `go generate ./api` plus generation reproducibility, Go formatting, `scripts/ci-go.sh` (test/race/vet), `docker compose config --quiet`, and `scripts/ci-integration.sh` for mock execution/recovery/replay.
- [x] Inspect the final dependency graph: public Git/process have no internal imports; agent has no workflow/Temporal dependency; events import no API/database implementation; orchestrator and worker have no application DB dependency. Confirm remaining runtime resources have the explicit owners in the design lifecycle table.
- [x] Record actual results and limitations in `docs/superpowers/verification/2026-10-29-workflow-packages.md`; get a whole-change review. Do not claim checks ran if unavailable.
- [x] Commit: `refactor(workflows): remove superseded paths and verify package ownership`.

## Completion

Implemented inline on `refactor/workflow-packages-inline`. Current package ownership,
independent review findings/fixes, executed verification and cutover limitations are
recorded in [the verification report](../verification/2026-10-29-workflow-packages.md).
The branch remains local; merge/push/deployment are separate decisions.
