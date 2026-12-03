# Web Workspace Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Deliver an accessible, responsive React/Vite workspace for real foreman conversations, connected experts, work visualization, and cancellation.

**Architecture:** The browser consumes only Briquettes APIs. A conversation application service validates scope and delegates session lifecycle and native A2A messaging, history, continuation, and subscriptions to the existing kagent integration. Briquettes serves the production frontend assets at its own origin.

**Tech Stack:** Go net/http, existing pinned A2A/kagent/Temporal SDKs, OpenAPI generation, React, TypeScript, Vite, React Router, TanStack Query, Radix Dialog, react-markdown, Lucide, Vitest, Testing Library, axe-core.

**Spec:** `docs/superpowers/specs/2026-12-03-web-workspace-design.md` (approved).

## Global Constraints

- All browser API traffic goes through Briquettes.
- Agent interactions must use its A2A integration.
- No stock imagery, decorative charts, fake telemetry, invented timestamps, progress percentages, or seeded application records.
- Expert transcripts are read-only in this increment.
- Target WCAG 2.2 AA interaction and presentation requirements.
- Generated wire types and A2A protocol types stay outside domain/application models.
- No external deployment, cluster changes, or live model calls are part of implementation verification.
- Follow root AGENTS.md, including contract-first REST changes, named operational constants, GoDoc, narrow consumer interfaces, and context propagation.

## Review Focus

- A send times out after provider acceptance: retain draft and surface uncertainty without automatic resubmission (Tasks 1, 3).
- A reader opens a long transcript while new content arrives: preserve position and reconcile stable identities on reconnect (Tasks 1, 3).
- An arbitrary session/task ID is supplied: restrict foreman reads to configured agent and expert reads to retained relationships (Tasks 1, 2).
- Cancellation is accepted before cleanup settles: distinguish requested from confirmed canceled, retaining history and cleanup caveats (Tasks 2, 4).
- Narrow layout, keyboard focus, and large Markdown/code content: keep navigation, composer, and dialogs operable without page overflow (Tasks 3, 4).

## Task 1: Conversation application and A2A boundary

**Files:**
- Create `internal/conversations/model.go`, `service.go`, `service_test.go`.
- Create `internal/kagent/conversation_reader.go`, `conversation_reader_test.go`, `conversation_stream.go`.
- Modify `internal/config/config.go`, `config_test.go`, `config/briquettes.yaml`.
- Modify `charts/briquettes/templates/_helpers.tpl` and affected chart tests/config fixtures.

**Interfaces:**
- Domain types: `Conversation`, `Task`, `Entry`, `Part`, `Page`, `SendRequest`, `Event` in `internal/conversations`.
- Service methods: `List(ctx, pageToken)`, `Create(ctx, requestID)`, `Get(ctx, conversationID, pageToken)`, `Send(ctx, conversationID, request)`, and `Observe(ctx, conversationID, taskID, yield)`.
- Provider interface supplies session discovery/read/create, paginated task history, message submission, and event observation using domain types. Work-item reader supplies retained item relationships.
- Configuration explicitly adds `Foreman config.AgentRef`, validated like expert references.

- [ ] Write service tests rejecting unrelated sessions/tasks, incorrect provider identities, and attempts to send directly to experts; assert configured-foreman discovery includes conversations without work items.
- [ ] Run `go test ./internal/conversations ./internal/config` and confirm the new tests fail before implementation.
- [ ] Implement domain records, scope validation, bounded pagination and input validation; keep provider types in `internal/kagent`.
- [ ] Write local official A2A fixture tests for task/history mapping, user and agent text, tool entries, thought omission, continuation identity, artifact updates, and cancellation of observation.
- [ ] Implement official session client create/list/get and A2A ListTasks/GetTask/SendMessage/SubscribeToTask operations. Preserve stable IDs and timeline metadata, enforce page/output bounds, propagate contexts, and close owned clients. Do not retry uncertain sends.
- [ ] Test an input-required foreman continuation retains the original task ID and a terminal-task continuation is rejected; test repeated page tokens fail explicitly.
- [ ] Update configuration fixtures and chart rendering for explicit foreman selection.
- [ ] Run `go test ./internal/conversations ./internal/kagent ./internal/config ./charts` and confirm pass.
- [ ] Commit as `feat(conversations): expose scoped A2A conversation operations`.

## Task 2: Briquettes contracts, event stream, and cancellation

**Files:**
- Modify `api/openapi.yaml`, generated `pkg/briquettesapi/api.gen.go`.
- Create `internal/server/conversations.go`, `conversations_test.go`, `stream.go`.
- Modify `internal/server/server.go`, `internal/coordination/workitems_client.go`, `cmd/api/main.go`.
- Create `internal/coordination/cancel_client_test.go`.
- Extend `tests/integration/messaging_tools_test.go` or add `tests/integration/web_conversations_test.go` using its local provider fixtures.

**Interfaces:**
- `GET/POST /api/conversations`: paginated foreman summaries and idempotent session creation.
- `GET /api/conversations/{id}`: bounded conversation/task snapshot with page token.
- `POST /api/conversations/{id}/messages`: body includes client message ID, text, and optional continuation task ID; returns accepted task reference.
- `GET /api/conversations/{id}/tasks/{taskId}/events`: browser SSE observation with normalized events, explicitly documented in OpenAPI.
- `POST /api/work-items/{id}/cancel`: validate retained open state, request Temporal cancellation, return 202 for requested cancellation; closed-state responses remain explicit.
- `coordination.Service.CancelWorkItem(ctx, id) error` invokes the existing workflow cancellation path.
- Keep existing `server.New` callers supported via an explicit options/composition seam where practical; do not broaden unrelated service interfaces.

- [ ] Define OpenAPI schemas and operations first; run `go generate ./api`.
- [ ] Write transport tests for malformed IDs, bounded bodies, not found, unavailable, invalid continuation, pagination, and accepted responses.
- [ ] Run `go test ./internal/server` and confirm new tests fail.
- [ ] Add focused handlers and error translation; compose the conversation service in `cmd/api`.
- [ ] Implement streaming outside strict JSON response serialization while retaining documented route validation and scope checks. Flush normalized SSE events, stop on disconnect/deadline, and emit explicit stream errors without leaking internals.
- [ ] Write cancellation service tests asserting existing workflow ID targeting, invalid/missing IDs, canceled idempotency, and completed-item behavior.
- [ ] Implement cancellation without termination or bypassing existing cleanup.
- [ ] Extend the in-memory integration journey: create foreman session, submit A2A message, observe retained expert linkage, read expert history, continue a waiting foreman task, and cancel the work item.
- [ ] Run `go test ./internal/server ./internal/coordination ./tests/integration`; regenerate again and verify generated output is reproducible.
- [ ] Commit as `feat(api): add conversation streaming and work cancellation`.

## Task 3: React conversation workspace

**Files:**
- Create `web/package.json`, lockfile, `tsconfig.json`, `vite.config.ts`, `index.html`.
- Create `web/src/main.tsx`, `app.tsx`, `styles.css`.
- Create `web/src/api/client.ts`, generated `schema.ts`, `query.ts`, `events.ts`.
- Create focused modules under `web/src/conversations/` for workspace, transcript, composer, connected context, and tests.
- Create shared accessible components under `web/src/components/`.

**Interfaces:**
- Browser routes `/conversations`, `/conversations/:id`, `/work`, `/work/:id`.
- API client derives request/response types from OpenAPI using pinned `openapi-typescript` and fetches only same-origin `/api` paths.
- Query layer owns canonical server state; event reducer merges append/replacement updates by stable task/entry/artifact identities.
- Draft storage is keyed by foreman conversation and cleared only on confirmed acceptance.

- [ ] Scaffold React/TypeScript/Vite with pinned lockfile inputs; add generation, typecheck, build, and test commands.
- [ ] Write component tests for starting a conversation, rendering actual provider states, failed/uncertain send preserving draft, and read-only expert inspection.
- [ ] Run the focused Vitest suite and confirm failures before components are implemented.
- [ ] Implement navigation, search, real empty states, graphite/violet visual tokens, responsive shell, and URL-addressable conversation routes.
- [ ] Implement safe Markdown/code rendering, collapsible tool activity, linked expert selection, composer, loading/error recovery, and meaningful status announcements.
- [ ] Implement subscription lifecycle and canonical read reconciliation on reconnect. Discover new tasks/experts with bounded refreshes; never resubmit sends as reconnect behavior.
- [ ] Test append/replacement reconciliation, deduplication, stream errors, drafts per conversation, and new-message indicators that preserve reader scroll position.
- [ ] Implement keyboard navigation, visible focus, reduced motion, accessible context drawers, and focus return.
- [ ] Run `npm --prefix web test -- --run` and `npm --prefix web run build` and confirm pass.
- [ ] Commit as `feat(web): add live foreman and expert conversation workspace`.

## Task 4: Work items, swim lanes, and accessible cancellation

**Files:**
- Create `web/src/work/WorkPage.tsx`, `WorkDetail.tsx`, `SwimLanes.tsx`, `CancelWorkDialog.tsx`, and focused tests.
- Modify conversation/work route linking and responsive styles.

**Interfaces:**
- Existing work-item collection/detail API supplies lifecycle and relationships.
- Conversation APIs supply actual role requests/tasks and state. Missing provider state is explicitly unavailable.
- Cancel dialog invokes the Task 2 endpoint and maintains requested state until canonical item status reports canceled.

- [ ] Write tests for role-based parallel lanes, repeated handoffs, absent expert sessions, unavailable task data, and foreman navigation.
- [ ] Write tests asserting cancel confirmation names the item, canceling the dialog makes no request, acceptance shows requested state, and canceled history remains visible.
- [ ] Run focused tests and confirm failures.
- [ ] Implement focused work filtering, item detail, role lanes with request inspection, repository/sandbox/completion context, and return-to-foreman navigation.
- [ ] Implement Radix confirmation dialog with initial safe focus, Escape, focus return, pending/error states, and closed-item behavior.
- [ ] Add axe checks for conversation, work detail, and dialog states; test focus and readable layouts at narrow widths.
- [ ] Run frontend tests and production build; inspect desktop and mobile browser states, including long code and populated lanes using isolated test fixtures only.
- [ ] Commit as `feat(web): add work swim lanes and cancellation controls`.

## Task 5: Runtime packaging, documentation, and complete verification

**Files:**
- Modify `Dockerfile`, `.dockerignore`, `.gitignore`, `.github/workflows/ci.yml`.
- Create `internal/webui/handler.go`, `handler_test.go`; modify `cmd/api/main.go` for static serving.
- Modify `README.md`, `docs/how-it-works.md`, `docs/workflow-contract.md`, `docs/events.md`, `docs/development.md`, and storage/recovery guide if required by new lifecycle behavior.

**Interfaces:**
- Briquettes serves production assets from the built frontend directory, with deep-link fallback only for UI paths; API/MCP/health routes retain precedence.
- Docker frontend build stage uses `npm ci` and `npm run build`; the final image includes generated assets.
- Local Vite proxies `/api` to Briquettes; production browser requests remain same-origin.

- [ ] Write static-handler tests for deep links, assets/content types, missing assets, and API/MCP route isolation.
- [ ] Run focused tests and confirm failures.
- [ ] Implement static serving with named filesystem conventions, no directory listing, safe fallback routing, and suitable cache behavior for hashed assets versus the shell.
- [ ] Integrate frontend production build and generated-type checks into CI and Docker.
- [ ] Document local development, configuration, real A2A operations, streaming/reconnect behavior, cancellation semantics, and existing authentication limitations in owning guides.
- [ ] Run frontend tests/typecheck/build, generated-contract reproducibility, `scripts/ci-go.sh`, and chart checks when installed tooling permits.
- [ ] Run browser QA at wide/narrow sizes with deterministic fixtures and automated accessibility checks; fix observed issues and rerun affected checks.
- [ ] Request an independent whole-change review, address actionable findings, and record verification evidence and live-service limits.
- [ ] Commit focused packaging/documentation changes and hand over runnable commands with verified results. No publishing, live model calls, or cluster modifications.
