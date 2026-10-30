# API Role Packages Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan inline, task by task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Organize the API by handler/service/repository responsibilities and make dashboard hosting API-owned.

**Architecture:** Thin root HTTP composition delegates to REST/A2A/middleware packages. Application services own execution/catalog behavior. Two SQL repositories retain atomic submission/publication operations on one caller-owned pool; database owns only infrastructure/migrations.

**Tech Stack:** Existing Go 1.27.1, net/http, generated OpenAPI, A2A SDK, Temporal SDK, pgx and existing frontend/testing tools.

**Spec:** [Approved API role design](../specs/2026-10-29-api-role-packages-design.md).

## Global Constraints

- Role-first packages; dashboard under internal/api. Preserve executable roles and orchestrator naming.
- Preserve routes, wire JSON, error classification, current schema/version 7, request limits and auth policy.
- No migrations, truncations, forwarding aliases, universal repositories or pass-through service frameworks.
- Preserve cancellation, process/background shutdown order, SSE backpressure, generation selection and cursor monotonicity.
- SQL migrations stay immutable; pgx.StrictNamedArgs and caller context stay in every SQL operation.
- Executable composition roots construct dependencies and own shared pool/client closure.
- No production test-support package or private helpers exported for tests.
- User approved implementation; execute inline without another approval checkpoint.

## Review Focus

- Filtered pages and concurrent publication must not skip events across high-water cursors.
- Duplicate/uncertain submissions must keep one winning plan and frozen snapshot.
- Publication or collection failures must roll back events, projections and checkpoints together.
- Public read/protected write classifications and malformed/encoded paths must remain identical.
- Moving handlers/dashboard must preserve streamed cancellation, source bytes and canonical navigation URLs.

## File ownership

| Existing | Target |
| --- | --- |
| api/executions | api/services/executions; delete unused repository-list query contract |
| Root catalog/repository HTTP listing behavior | api/services/catalog; retain wire translation in handlers/rest |
| internal/dashboard (all assets/tests/artwork) | api/dashboard; update imports/CI/commands |
| database/plans.go, execution/detail/ordering reads | repositories/executions |
| database ingestion/collection/processing/event queries | repositories/events |
| shared nextCursor SQL | repositories/internal/publication |
| Root REST handlers/wire/validation/openapi/SSE | handlers/rest |
| Root A2A protocol adapter/unsupported methods | handlers/a2a |
| Root authorization/logging | handlers/middleware |
| Root HTTP response serialization | handlers/internal/respond |
| api/http.go | api/server.go, thin handler composition |
| database connection/config/migrations | remain database |

## Task 1: Application services and API-owned dashboard

**Files:** Move api/executions to api/services/executions and dashboard to api/dashboard. Create services/catalog/{service,messages,service_test}.go. Update root catalog/repositories handlers, cmd/api composition, transport fixtures, imports, frontend CI and current docs/commands.

**Interfaces:**
- Existing executions.Service/Queries move without signatures changing, except retired Queries.Repositories/RepositoryFilter/RepositoryPage and QueryRepository.Repositories are removed with Task 2's unused SQL path.
- catalog.Reader exposes Repository(string)(workflowcatalog.RepositoryConfig,bool), Repositories()[]workflowcatalog.RepositoryConfig, Template(string)(definition.Definition,bool).
- catalog.New(Reader)*Service; Service.Repositories(context.Context, Filter)(Page,error), Service.Workflows(context.Context,string)([]Workflow,error).
- Filter{After string;Limit int}; Page{Items []Repository;NextCursor string}; Repository{ID,URL,BaseBranch string;Workflows []string}; Workflow{ID,Template,Description string;Inputs map[string]definition.InputDeclaration}.
- Catalog service owns sorted listing, default limit 100/max 500 and hidden injected workflow inputs. ErrUnavailable, ErrNotFound, ErrInvalid remain transport-independent errors; REST maps them to existing response statuses/copy.

- [x] Add TestCatalogPaginationIncludesEmptyRepositories and TestWorkflowListingHidesInjectedInputs using deliberately unordered reader data, exact next cursor and detached input/default values. Run `go test ./internal/api/services/catalog`: expected missing implementation/FAIL.
- [x] Move existing packages and write catalog behavior. Update executable dependency construction and transport fixtures; handlers only map application results into generated wire types.
- [x] Keep catalog startup/snapshot integration tests; test canceled catalog calls preserve context cancellation.
- [x] Run `go test -p 1 ./internal/api/... ./cmd/api ./cmd/submit` and `node --test internal/api/dashboard/*.test.mjs`: expected PASS. Update paths before running them.
- [x] Commit `refactor(api): group services and dashboard by ownership`.

## Task 2: Focused SQL repositories and transaction ownership

**Files:** Create repositories/{executions,events}/repository.go and move SQL into feature files; create repositories/internal/publication/cursor.go. Move persistence integration tests to repositories role; leave connection/migration tests with database. Update cmd/api and cmd/events-reprocess.

**Interfaces:**
- Each repository has New(*pgxpool.Pool)*Repository and never closes the pool.
- executions.Repository implements Submission, SavePlanAndExecution, ConfirmStart, Execution, Executions, Detail with current signatures/types from services/executions and workflow models.
- events.Repository implements Ingest, Record, Events, ExecutionExists, Pending, Publish, Reprocess, SessionEvents, CaptureStart, TrackExecution, Collections, CommitCollection with current internal/events consumer signatures.
- publication.NextCursor(context.Context,pgx.Tx)(int64,error) owns the shared counter update.
- Event publication/checkpoint transactions remain entirely inside events.Repository. Move event correlation/publication normalization into an internal/events-owned pure function called with persisted metadata/cursor; do not split commits.

- [x] Add/port TestSplitRepositoriesSharePublicationCursor and compile the original submission/publication/collection regression tests against the two new repositories. Initial `go test ./internal/api/repositories/...` expected missing packages/FAIL.
- [x] Split SQL, retaining original transaction scopes and selected-generation snapshots. Remove unused distinct-repository listing types/methods/exclusive tests; retain execution read/order cases from those files.
- [x] Replace aggregate database.New/Repository consumers with concrete execution/event repositories. Keep test fixtures in _test.go files and use public contracts; no fake production aggregate facade.
- [x] Run `go test -p 1 ./internal/api/repositories/... ./internal/api/database/... ./cmd/api ./cmd/events-reprocess`: expected PASS, including duplicate plan race, forced SQL publication failure rollback, checkpoint conflict, reprocessing ordering and fresh/up/down migration coverage.
- [x] Commit `refactor(api): separate execution and event repositories`.

## Task 3: Transport packages and thin root composition

**Files:** Create handlers/{rest,a2a,middleware} and handlers/internal/respond. Move root REST/A2A/wire/validation/openapi/stream/auth/logging files. Keep server.go at API root. Move focused private tests to owners and retain composed wire/auth/dashboard contract tests at root.

**Interfaces:**
- rest.NewHandler(Executions,Config)http.Handler implements the complete generated strict REST interface. Its Executions consumer retains Submit/Status/Cancel/Health; Config carries execution queries, catalog service, artifact store, event ingest/query dependencies and public URL.
- a2a.NewHandler(Executions)http.Handler consumes Submit/Status/Cancel. a2a.NewAgentCardHandler(publicURL string)http.Handler preserves HEAD behavior and current discovery metadata.
- middleware.Authorize(token string)func(http.Handler)http.Handler and middleware.LogRequests(http.Handler)http.Handler preserve route/access policy and response-controller forwarding.
- respond.JSON(context.Context,http.ResponseWriter,int,any) and respond.Error(context.Context,http.ResponseWriter,int,error) own common HTTP encoding/logging, with media type/header constants at this owner.
- Root api.NewHandler retains its current call shape where practical, consuming rest.Executions and root Config; root Config.Events refers to rest.EventsConfig directly rather than an alias. Cmd roots refer to the actual owning types.

- [x] Port tests proving direct REST/A2A handler construction with application fakes, plus focused middleware malformed/encoded path and flush/controller tests. New package test commands initially FAIL for missing constructors.
- [x] Extract protocol implementations, remove parent-package dependencies and root business logic, and update executable/test consumers without forwarding adapters.
- [x] Preserve composed HTTP tests for cancellation, null inputs, protected writes/public reads, bounded upload/download, SSE cursor/backpressure and application/Temporal identity distinctions.
- [x] Run `go test -p 1 ./internal/api/... ./cmd/... ./tests/integration`: expected PASS; frontend tests still pass.
- [x] Commit `refactor(api): isolate handlers and middleware from composition`.

## Task 4: Final acceptance, documentation and whole-change review

**Files:** Update current README/architecture/workflow/operations docs, API/dashboard README, CI scripts/Docker contexts if needed; write docs/superpowers/verification/2026-10-29-api-role-packages.md.

- [x] Audit no obsolete dashboard/executions imports, aggregate database repository, HTTP business decisions, generated wire imports in services/repositories, pgx/Temporal clients in handlers, or concrete repository imports in services.
- [x] Verify applied SQL bytes unchanged, no OpenAPI wire changes and no migrations. Check exported comments, goimports and zero embedlit suggestions.
- [x] Run dashboard Node tests, artwork reproducibility, `go generate ./api` twice with equal output, `docker compose config --quiet`, `scripts/ci-go.sh` (test/race/vet), and isolated `scripts/ci-integration.sh` recovery/replay. Expected all PASS.
- [x] Request one fresh whole-change review against this plan/spec and baseline. Fix important findings with reproducing tests; record actual verification, decisions and limitations.
- [x] Commit `docs(api): verify role packages and responsibility boundaries`.
