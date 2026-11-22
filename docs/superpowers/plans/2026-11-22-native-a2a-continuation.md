# Native A2A Continuation Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Continue explicitly selected expert requests on their original native A2A tasks while retaining asynchronous notifications.

**Architecture:** Existing expert tools accept an optional request handle. Coordination resolves the original request and dispatches to its retained task and conversation; kagent owns native state and payload interpretation. Notifications remain asynchronous and identify distinct native events.

**Tech Stack:** Go, Temporal SDK, a2a-go/v2, MCP, checked-in OpenAPI generation.

**Spec:** `docs/superpowers/specs/2026-11-22-native-a2a-continuation-design.md`

## Global Constraints

- Use `request_id` throughout public request handles; remove `response_id` without aliases.
- No assignment system, result schemas, automatic answers or approvals, role changes, or prompt rewrites.
- Expert results remain free-form. Terminal tasks never reopen.
- Keep default checks independent of Docker, external infrastructure, and model calls.

## Review Focus

- Unknown, foreign-work-item, or wrong-expert handles must fail before dispatch.
- A completed task discovered immediately before sending must reject continuation.
- Repeated INPUT_REQUIRED states with different questions must each notify.
- A current question must not be hidden by an earlier artifact.
- A continuation must preserve task identity, conversation identity, and webhook routing.

### Task 1: Standardize the request handle contract

**Files:** `api/openapi.yaml`, generated `pkg/factoryapi/api.gen.go`, `internal/experts/model.go`, `internal/experts/validation.go`, `internal/mcpserver/schemas/br_{send_*,get_*}_*.tool-input.schema.json`, `internal/mcpserver/tools.go`, request-handle consumers in coordination/server/workitems and their tests.

**Interfaces:** `MessageRequest` gains optional `RequestID string` with `json:"request_id,omitempty"`; `MessageResponse` and `ResponseRequest` expose `RequestID` as `request_id`.

- [ ] Add failing transport and validation tests: all five send tools accept optional request_id, all reads require request_id, results expose request_id, old response_id is rejected by strict input schemas.
- [ ] Run `go test ./internal/experts ./internal/mcpserver ./internal/server` and confirm contract tests fail.
- [ ] Change OpenAPI first, regenerate with the pinned command in `api/generate.go`, then update authored schemas, Go contracts and consumers. Preserve underlying IDs. Do not edit generated output manually or rewrite prompts.
- [ ] Run the same tests and check generation is reproducible.
- [ ] Commit as `refactor(experts): standardize request handles on request_id`.

### Task 2: Continue native tasks and preserve payload meaning

**Files:** `internal/coordination/workitem.go`, `expert_dispatch.go`, `client.go`, `internal/kagent/client.go`, `results.go`, corresponding tests.

**Interfaces:** `kagent.SendRequest` gains optional `TaskID string`. `Client.Send(context.Context, SendRequest) (TaskRef, error)` sets both native IDs for continuation and rejects changed returned identities. Continuation returns the original Briquettes request handle.

- [ ] Add failing workflow tests for explicit targeting, unchanged original handle, unknown/wrong-expert targeting, and no target creating a separate request. Add wire tests asserting both native IDs and distinct per-send message IDs.
- [ ] Add native state tests covering terminal rejection (completed, failed, canceled, rejected), INPUT_REQUIRED continuation, and other native nonterminal states according to the installed supported protocol. Verify current state immediately before targeted sends; retain provider errors if a race closes the task afterward.
- [ ] Add payload tests proving INPUT_REQUIRED and AUTH_REQUIRED use current status-message content despite older artifacts, while completion retains free-form artifact content. Verify active states do not report stale answers.
- [ ] Run `go test ./internal/coordination ./internal/kagent` and confirm new assertions fail.
- [ ] Implement resolution under existing coordination synchronization, preserve original request routing, and separate unique send identity from stable request identity. Keep state translation at kagent's boundary; use named constants and documented error classification.
- [ ] Run the same focused tests and commit as `fix(experts): continue explicitly targeted A2A tasks`.

### Task 3: Preserve successive asynchronous notifications

**Files:** `internal/kagent/response_webhook.go`, `internal/server/server.go`, `internal/coordination/response_ready.go`, relevant tests, `docs/workflow-contract.md`, `docs/events.md`, `docs/how-it-works.md` where applicable.

**Interfaces:** Preserve `ResponseReady` request/task/conversation routing and carry native event identity/state information needed for distinct notices. Keep provider event details at the integration boundary. Use distinct deterministic notice message IDs for distinct events.

- [ ] Inspect the installed A2A SDK and authoritative protocol documentation to establish supported push payload shapes and event identity before changing decoding. Add fixture tests for those shapes, unrelated updates, malformed payloads, and duplicate deliveries.
- [ ] Add an in-memory workflow regression: initial send, INPUT_REQUIRED, targeted reply, another INPUT_REQUIRED, targeted reply, completion. Assert same task/conversation, same Briquettes handle, three independently delivered notices, and no terminal continuation. Include fast events before dispatch acceptance and mismatched identities.
- [ ] Run `go test ./internal/kagent ./internal/server ./internal/coordination` and confirm failures.
- [ ] Replace the permanent notified boolean with event-aware handling. Keep later events deliverable, retries idempotent, webhook routing stable, and cancellation behavior intact. Update owning guides and tool descriptions without changing prompts.
- [ ] Run focused tests, then `go test ./...` and the repository's applicable generation/static checks from `docs/development.md`. Inspect the diff for unrelated changes and prompt modifications.
- [ ] Commit as `fix(experts): preserve successive A2A response notifications`.

## Execution

Recommended: implement inline in this session because all three tasks share request identity and notification behavior. No delegated implementation is needed. Review the plan before implementation.

## Verification and decisions

Implemented on `feat/native-a2a-continuation` in the current checkout, per the user's branch preference. Kept one focused change rather than three intermediate commits because request identity crosses all three tasks.

The only notice-template edit replaces the old handle name with `request_id`; agent instructions and roles are unchanged. No secret or configuration changes were made.

Native task snapshots and status events are accepted as webhook payloads. SHA-256 identities over the decoded/re-encoded JSON body deduplicate repeated payloads; timestamps and message IDs distinguish successive questions. No new result format is introduced.

Final review identified unknown-state continuation and reused failure-notice IDs. Both were reproduced by failing regression tests and fixed; focused tests then passed. Added HTTP payload identity coverage for two INPUT_REQUIRED questions and completion.

Verified `scripts/ci-go.sh run` (vet, all tests, race tests), reproducible OpenAPI generation, and `git diff --check`. Default checks use no live model calls or external infrastructure.
