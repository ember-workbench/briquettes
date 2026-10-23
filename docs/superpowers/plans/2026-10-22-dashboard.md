# Basic Live Dashboard Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** Let users choose a repository and job, inspect workflow state, and watch saved and live agent output without browser credentials.

**Architecture:** Embed a plain HTML/CSS/JavaScript page in the existing Go API. Reuse history queries and SSE, add repository discovery and job timestamps, and explicitly allow public viewing routes while retaining authenticated mutations.

**Tech Stack:** Go, net/http, embed, OpenAPI/oapi-codegen, pgx/PostgreSQL, browser ES modules and EventSource, Node's built-in test runner for pure frontend state.

**Spec:** `docs/superpowers/specs/2026-10-22-dashboard-design.md`

## Global Constraints

- Serve the dashboard at `/` with `/dashboard` as an alias; JSON service information is at `/api/service-info`.
- No frontend build, external CDN or new runtime service.
- Repositories come only from recorded jobs; this version is read-only.
- Repository cursors have a 4,096-byte maximum; reuse history default/maximum page sizes.
- Refresh status, history and loaded job pages every 5 seconds while visible.
- Retain a maximum rendered window of 2,000 events; retain cursors as strings.
- Define REST changes in OpenAPI before implementation; regenerate and never hand-edit generated files.
- Use named constants, context-aware I/O, narrow consumer interfaces and StrictNamedArgs.
- Retain API_TOKEN configuration and current history startup behavior.
- Do not add raw terminal streaming, interactive input, Claude capture or a full configured graph.

## Review Focus

- Switching jobs during a slow fetch must prevent stale results and events from changing the new selection.
- Large cursor values and replacement generations must preserve resume precision and avoid duplicate output.
- Empty/partial histories and late events must remain distinguishable from completed collection.
- Repository names, agent content and original-record links must never execute HTML or unsafe URLs.
- Malformed or lookalike read routes must not permit authenticated mutations or internal reads.

## File structure

- `internal/history/repositories.go`: discovery types and validation; extend the query repository seam in `queries.go`.
- `internal/history/postgres/repositories.go`: distinct repository discovery and pagination.
- `internal/history/record.go`, `postgres/queries.go`: optional job timestamps derived from existing execution JSON.
- `internal/api/repositories.go`, `history_wire.go`: generated REST translation.
- `internal/api/auth.go`: exact public read classification.
- `internal/dashboard/dashboard.go`: embedded asset handler with an explicit asset allowlist.
- `internal/dashboard/static/index.html`, `style.css`: page structure and styling.
- `internal/dashboard/static/state.mjs`: pure selection, pagination, event reduction and ordering.
- `internal/dashboard/static/render.mjs`: safe DOM rendering and source inspection.
- `internal/dashboard/static/app.mjs`: browser fetch, EventSource, navigation and polling lifecycle.
- Adjacent Go tests and `internal/dashboard/state.test.mjs`: contract, persistence, auth, asset and state behavior.

### Task 1: Repository discovery and recorded job timestamps

**Files:** Modify `api/openapi.yaml`, generated `pkg/factoryapi/api.gen.go`, `internal/history/queries.go`, `record.go`, `internal/history/postgres/queries.go`, `internal/api/history_wire.go`. Create `internal/history/repositories.go`, `repositories_test.go`, `internal/history/postgres/repositories.go`, `repositories_test.go`, `internal/api/repositories.go`, `repositories_test.go`.

**Interfaces:** Add `RepositoryFilter{After string; Limit int}` and `RepositoryPage{Items []string; NextCursor string}` in history. Add `Repositories(context.Context, RepositoryFilter) (RepositoryPage, error)` to QueryRepository, Queries and postgres.Repository. Generated operation is `ListRepositories`. Add optional `StartedAt` and `ClosedAt` time pointers to history.Job and equivalent optional wire properties.

- [x] **Step 1: Define the wire contract and generate.** Add `GET /api/repositories` with cursor/limit parameters, a string-array page response and 400/503 responses. Pin limit defaults/maxima to 100/500 and cursor maximum to 4,096 bytes in validation. Add optional date-time job timestamps. Run `go generate ./api`; inspect generated interface and compile errors to identify every query stub needing the new method.
- [x] **Step 2: Write failing query and persistence tests.** Assert distinct nonempty repository URLs, lexical exclusive pagination without duplicates, empty items as `[]`, invalid limits, and a 4,097-byte cursor rejected. Seed multiple executions for a job: earliest nonnull start becomes started_at; closed_at is the latest execution's close time, absent while that execution remains open. Assert job identity and recorded-cursor ordering stay unchanged. Add API tests for the generated page/timestamp shape and missing history returning 503.
- [x] **Step 3: Confirm failures.** Run `go test ./internal/history/... ./internal/api`; require failures attributable to the new contract or missing implementation. PostgreSQL tests require Docker or TEST_DATABASE_URL; do not silently skip them.
- [x] **Step 4: Implement discovery and timestamp projection.** Validate through Queries, use history-owned `RepositoryCursorLimit = 4096`, and query distinct values with named parameters and deterministic lexical collation. Fetch limit+1 rows to determine the next page; emit an empty next_cursor when exhausted. Derive job timestamps from persisted execution bodies, with latest execution ordered by start time and execution ID as a tie breaker. Keep missing timestamps null and avoid provider calls or schema changes. Populate timestamp fields in job/list/history wire conversions without changing existing pagination semantics.
- [x] **Step 5: Verify and commit.** Run `go test ./internal/history/... ./internal/api`, `go generate ./api`, then confirm generated files do not change on a second generation. Commit as `feat(history): expose repositories and run timestamps`.

### Task 2: Public viewing routes and embedded dashboard shell

**Files:** Modify `api/openapi.yaml`, generated `pkg/factoryapi/api.gen.go`, `internal/api/auth.go`, `auth_test.go`, `http.go`, `tests/integration/auth_test.go`. Create `internal/dashboard/dashboard.go`, `dashboard_test.go`, and `static/index.html`, `style.css`.

**Interfaces:** Export `dashboard.NewHandler() http.Handler`; mount exact `GET /{$}`, exact `/dashboard` and an explicit `/dashboard/` asset allowlist from api.NewHandler. Serve `/dashboard` and `/dashboard/` as the same page. Asset paths are `/dashboard/style.css`, `/dashboard/state.mjs`, `/dashboard/render.mjs`, `/dashboard/app.mjs`.

- [x] **Step 1: Write failing auth/asset tests.** Exercise unauthenticated job list/status/history/events/SSE/source/artifact reads and repository discovery, with configured and empty tokens. Prove routing reaches the expected handler rather than 401 (or the auth-layer configuration 503). Assert POST submission/cancel/A2A/internal ingestion/upload remain protected. Test encoded separators, extra path segments, unknown assets, POST dashboard paths, and `/jobs-like` prefixes. Assert `/` serves HTML, `/api/service-info` serves JSON, assets have correct MIME types, and unknown paths do not return the page.
- [x] **Step 2: Confirm failures.** Run `go test ./internal/api ./internal/dashboard`; require failures from protected reads/missing dashboard.
- [x] **Step 3: Implement public viewing and shell.** Apply explicit `security: []` to approved GET operations and remove their obsolete 401 response declarations; regenerate. Classify only approved route shapes and methods in middleware; retain existing health/discovery behavior. Embed only known assets and support GET/HEAD dashboard assets. Build accessible selectors, run list, detail header, timeline, connection state, output area, source inspector, Load more and Jump to latest controls. Link local ES modules; no credentials or remote scripts. Preserve the history startup token gate.
- [x] **Step 4: Verify and commit.** Run `go test ./internal/api ./internal/dashboard` and `go test ./tests/integration -run Auth` against the configured integration stack when available. Recheck public read responses validate against OpenAPI. Commit as `feat(api): serve dashboard with public viewing routes`.

### Task 3: Saved/live output, run navigation and observed workflow state

**Files:** Create `internal/dashboard/static/state.mjs`, `render.mjs`, `app.mjs`, `internal/dashboard/state.test.mjs`. Modify `static/index.html`, `style.css`, `README.md`, `docs/execution-history.md`, and `scripts/ci-go.sh` to include pure JS checks where Node is available in CI (ensure Node setup in the owning workflow if needed).

**Interfaces:** state.mjs exports `createState()`, `selectJob(state, repository, jobId)`, `applyEvent(state, event)`, `mergeJobs(state, jobs)`, `sortedJobs(state)`. Selection increments a revision counter; asynchronous callbacks must match it. State contains string cursors, event-ID/generation bookkeeping and a bounded event window. render.mjs exports `render(root, state, actions)`. app.mjs owns DOM initialization, request AbortControllers and the single EventSource; no browser globals in state.mjs.

- [x] **Step 1: Write failing pure-state tests.** Use `node:test` and `node:assert/strict`. Assert string cursor `9007199254740993` stays exact; duplicate IDs do not append; older generations cannot replace newer; provider item updates coalesce within their session but never across sessions. Assert 2,001 events retain 2,000 with an omission notice. Assert switching jobs clears output, changes the revision and makes previous callbacks stale. Test running-first ordering, missing dates, deterministic ID ties, changed states replacing existing jobs and unknown event payload preservation.
- [x] **Step 2: Confirm failures.** Run `node --test internal/dashboard/state.test.mjs`; require missing module/behavior failures.
- [x] **Step 3: Implement state reduction.** Name the 2,000-event and 5,000-millisecond constants. Keep deduplication and item indexes bounded along with retained events. Scope provider item keys by execution/session/item ID and generation. Preserve every event type in inspectable form, including scheduler timers, legacy raw chunks and lifecycle/capture facts. Use safe text rendering for all payloads; URLs for source/artifact fetches are constructed solely from encoded IDs under the current origin.
- [x] **Step 4: Implement browser lifecycle and rendering.** Fetch paginated repositories and jobs with Load more controls and partial-list notices. Reread loaded job pages on refresh and probe the trailing cursor for insertions; update existing job state by ID. Persist selection in URL query parameters and handle browser back/forward. Abort old requests and close old SSE on selection changes. Start one EventSource without a cursor for initial replay, listen to named history events, and retain the string cursor for explicit reopen. Show connecting/connected/reconnecting states. Keep SSE open after job completion. Pause periodic fetches while hidden and refresh immediately on visibility return. Render current Temporal status separately from recorded history so a failed live request cannot erase stored evidence. Include step/visit/session grouping, activity attempts, snapshot times, collection/processing warnings and missing Claude capture messaging. Implement bottom-aware scrolling, Jump to latest, bounded omission notice, replay reset and on-demand source inspection/artifact links.
- [x] **Step 5: Run automated and browser verification.** Run `node --test internal/dashboard/state.test.mjs`, `go test ./...`, `go test -race ./internal/... ./pkg/... ./cmd/...`, `go vet ./...`, `go generate ./api`, and `git diff --check`. Inspect CI generation scripts and assert regeneration is unchanged. Run the mock stack via `scripts/ci-integration.sh` with Docker and inspect `/dashboard` in the browser. Verify visible agent text and command results while a run is active, historical replay, network interruption/reconnect without duplicate rows, switching jobs during delayed fetches, HTML-like output rendered literally, unknown types/source inspection, partial pagination, retained history during Temporal failure, scroll pause/jump, and late output after completion. Record actual results and any unavailable infrastructure in `docs/superpowers/verification/2026-10-22-dashboard.md`; do not claim unrun checks passed.
- [x] **Step 6: Document and commit.** Update setup docs with `/dashboard`, public read exposure, protected writes, token-required history startup, event timing, Claude limitation and the observed-timeline scope. Commit as `feat(dashboard): display live agent output and workflow state`.

## Execution handoff

Recommend native execution in this session: three tightly connected tasks share API
contracts and frontend state, and the first version has deliberately limited scope.
Review this plan and choose native execution or subagent-driven execution before
starting product code. Use the worktree and execution skills at that point; preserve
the committed design on `feat/live-dashboard`.

## Execution record

Implemented on `feat/live-dashboard`. Native execution was approved in conversation.
Tasks were committed together as one dashboard feature because the generated
routing, handler composition and embedded assets form a single reviewable delivery.
The frontend checks run in a dedicated CI step with Node 22 rather than inside
the Go-only verification container. See the verification note for commands and
results. Automated browser access was unavailable; the user reviewed and approved
the actual styled page through the local sample-event server. Browser-only edge
cases remain a manual verification limitation.

Follow-up: user approved serving the dashboard at the origin root and moving
JSON service information to `/api/service-info`. Updated OpenAPI/generated clients,
public route classification, root/HEAD tests and current documentation.

API namespace follow-up: update OpenAPI paths before regenerating; add shared
handwritten route constants; migrate dashboard/CLI/worker publication, A2A card,
status links, auth path matching and local Compose probes. Keep standard agent
card discovery and a legacy `/health` probe alias. Add failing namespaced routing,
web-path separation and client tests, then verify full Go/JS tests, race/vet,
reproducible generation and the isolated Docker integration stack. Update pull request
with the final namespace, client rollout implications and validation evidence.
