# Workflow Cancellation Implementation Plan

> **For agentic workers:** Use superpowers:executing-plans to implement this plan task-by-task.

**Goal:** Temporal cancellation cancels the retained item and active requests in all associated conversations.

**Architecture:** The workflow handles cancellation and owns cleanup. The kagent
adapter calls the existing A2A cancellation method. In-flight sends settle before
cleanup lists sessions; queued sends stop.

**Tech Stack:** Go, Temporal SDK, A2A, generated OpenAPI.

**Spec:** ../specs/2026-11-22-work-item-cancellation-design.md

## Global Constraints

No direct cancellation API/tool. Completion stays unchanged. No compatibility
scaffolding. Cleanup is bounded and failures remain observable.

## Review Focus

- Acceptance racing with cancellation must retain the returned task identity.
- Failure on one cancellation must not skip other tasks.
- Provider completion racing with cancel must be treated as already stopped.
- Canceled items remain queryable and cannot accept completion updates.
- Queued requests must not dispatch after cancellation.

### Task 1: Provider cancellation

Files: internal/kagent/client.go, internal/kagent/client_test.go.
Produces: Client.CancelRequests(context.Context, string, string) error.
- [x] Run existing failing protocol test, then add identity, race and error cases.
- [x] Implement identity-checked cancellation with terminal-state handling.
- [x] Run go test ./internal/kagent.

### Task 2: Workflow cancellation

Files: internal/coordination/{cancellation.go,activities.go,client.go,workitem.go,
expert_dispatch.go,workitem_test.go}, internal/workitems/model.go,
api/openapi.yaml, pkg/briquettesapi/api.gen.go.
Consumes: Client.CancelRequests via Remote.CancelRequests(context.Context, string, string) error.
Produces: retained canceled state and cancellation activities.
- [x] Extend failing workflow reproduction with retained state, in-flight/queued
  sends, foreman and expert sessions, empty cancellation and failure isolation.
- [x] Update OpenAPI status first, regenerate transport, add domain constant.
- [x] Implement bounded session cleanup, settle in-flight expert/notice sends, stop queued sends.
- [x] Reject completion after cancellation; keep completion behavior unchanged.
- [x] Run go test ./internal/coordination ./internal/kagent.

### Task 3: Verification and documentation

Files: docs/workflow-contract.md, docs/operations/storage-and-recovery.md.
- [x] Document cancellation scope, bounds and terminate/uncertain-dispatch limits.
- [x] Run scripts/ci-go.sh run and reproducible generation; review final diff.
- [x] Publish a focused pull request when requested; do not merge.

## Execution record

- Initial workflow reproduction failed with no remote cancellation and retained
  item status `open`; the original adapter had no cancellation method.
- Scope narrowed to Temporal cancellation only, then expanded from expert tasks
  to all tasks in retained foreman/expert sessions by user direction.
- Session-based regression tests failed before the session sweep implementation.
- Integration fixtures needed ListTasks/CancelTask and real session routing when
  test cleanup began exercising production cancellation; those fixtures and a
  foreman/expert cancellation integration case were added.
- `scripts/ci-go.sh run`: passed vet, full default suite, and race suite.
- `go generate ./api`: generated SHA-256 unchanged on repeat generation.
- Code review identified timeout isolation and unnecessary transcript retrieval.
  Both reproduced in failing tests and fixed. Application cancellation uses
  requests/responses terminology; task-specific logic remains in kagent.
  Follow-up review found no material issues; two comment terminology leftovers
  were corrected. Final vet, full tests, and race checks passed.
- Implementation branch: `fix/workflow-cancellation`. No deployment.
