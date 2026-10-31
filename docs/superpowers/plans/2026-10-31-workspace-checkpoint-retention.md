# Evolving Workspace Save and Retention Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** Keep one evolving saved workspace per execution/group, replace it safely after each collected step, and retain its latest saved state regardless of the execution outcome.

**Architecture:** The manager owns rsync staging, publication and old-copy retirement. Existing workflow activities and completion paths remain unchanged. Keep the latest manager directory after success, failure or cancellation; scheduled cleanup of old execution directories is a separate future feature.

**Tech Stack:** Go, Temporal Go SDK, rsync/restricted SSH, standard-library filesystem operations, existing integration fixtures.

**Spec:** [One evolving workspace design](../specs/2026-10-31-workspace-checkpoint-retention-design.md)

## Global Constraints

- Successful Save advances current state even if business work failed. No last-successful-business-step rollback policy.
- Preserve the previous complete save until replacement publication. Keep published generations immutable when sharing unchanged files.
- Preserve checkouts, native conversations/IDs, receipts and existing credential exclusions.
- No separate per-step deletion activity. Existing worker Cleanup remains distinct.
- No final deletion activity, completion helper, terminal-outcome cleanup branch or new activity timeout. Keep the latest saved directory for every end state.
- Preserve pending/quarantined evidence. The flush ticket remains separate.
- No compression, cache exclusions, REST/database changes or production deletion. Scheduled retention, eligibility rules and TTLs are a separate future feature.
- Coordinated drain/new-execution cutover; no claim of live old-history compatibility.
- Follow AGENTS.md; real transfer/multi-layer tests belong in tests/integration.

## Review Focus

- Interrupted publication or source loss leaves one complete restorable generation (Task 1).
- Lost Save response after worker cleanup/loss returns the same identity without fetching again (Task 1).
- Failed-step partial work and native conversation become current without masking the business error (Tasks 1–2).
- Success, failure and cancellation all leave the latest saved manager directory and schedule no final deletion (Task 2).
- Replacement preserves other executions/groups and undelivered evidence; retirement failure leaves Save successful (Tasks 1–2).

---

### Task 1: Save and replace inside the manager

**Files:**
- Modify: internal/workspacemanager/manager.go
- Create: internal/workspacemanager/current.go
- Create: internal/workspacemanager/current_test.go
- Modify: internal/workflows/workspaceflow/contract.go (current-state semantics comments)
- Modify: pkg/rsync/client.go
- Create: pkg/rsync/client_test.go
- Modify: tests/integration/workspace_manager_test.go

**Interfaces and storage:**
- Preserve Manager.Setup/Save/Cleanup signatures and CopyRef wire fields. A CopyRef is a Save identity, not a rewind promise.
- Add rsync `SyncWithBasis(ctx context.Context, endpoint, source, destination, basis string, excludes ...string) error` for downloads. Existing Sync remains unchanged; use private argument construction rather than arbitrary caller flags.
- Store a CopyRef in `<execution>/<group>/current.json`. Flatten finalized paths to copies/<SHA-256-of-CopyRef>, resolved by CopyPath; use .staging/<same-id> outside transferred payload. Run/step/visit identity stays in metadata. Define names/modes as package constants.
- Private Manager methods: `readCurrent(ctx context.Context, executionID, group string) (workspaceflow.CopyRef, bool, error)` and `publishCurrent(ctx context.Context, ref workspaceflow.CopyRef) error`. Bound reads, validate identity, sync/close explicitly and publish by same-filesystem temporary-file rename.
- Serialize public manager I/O with workspace.AcquireStateRead/Write against the manager root. The root lock stays outside replaceable generation directories; avoid nested locking in private helpers.

- [x] Add publication tests: absent/corrupt manifests, wrong identities, incomplete staging, interruption before/after publication. Assert pre-publication failure leaves old manifest/bytes intact; post-publication failure leaves a complete new generation selectable.
- [x] Add rsync argument tests: validated absolute --link-dest basis, unchanged credential exclusions, no --inplace. Run `go test ./pkg/rsync ./internal/workspacemanager -count=1`; confirm new expectations fail before implementation.
- [x] Implement staging transfer with --link-dest against immutable current. Recreate incomplete staging on retry; finalize only after rsync and existing target-generation validation succeed. Never seed staging by fully copying current or change shared published contents/metadata. Integration assertions must prove an unchanged file shares its basis inode while changed files remain independent.
- [x] Publish finalized generation through current.json, then retire superseded copies/abandoned staging for this group under the same lock. Validate containment/reject symlink traversal; never delete current. Publication failure fails Save. Retirement failure logs and leaves Save successful; later saves can retry removal.
- [x] Before worker access, recognize an exact already-published Save and return its CopyRef. Reconcile a finalized-but-not-published generation only with validated manager-owned completion metadata; an existing partial directory is not completion. Reject stale older Save retries after a newer generation is current, rather than rewinding or recollecting cleaned files. Cover lost responses and repeated/stale Save/Cleanup.
- [x] Setup always restores manager current for this execution/group, even if Source describes an older generation. Validate Source identity; if it indicates established state and current is absent, fail. No Source plus existing current restores current; neither means first-use empty setup. Worker Cleanup must validate its Save against current to avoid clearing newer state.
- [x] Add real-transfer tests for BusinessFailed=true: collected edits and exact native conversation state become current, previous generation retires, and the business error remains unchanged. Transfer failure preserves old current and still skips worker Cleanup.
- [x] Run `go test ./pkg/rsync ./internal/workspacemanager -count=1`; expect PASS. Commit: `feat(workspace): save and replace current execution state`.

### Task 2: Verify recovery, storage and end-state retention

**Files:**
- Modify: tests/integration/workspace_session_test.go
- Modify: tests/integration/session_recovery_test.go
- Modify: tests/integration/managed_workspace_test.go
- Modify: tests/integration/workspace_manager_test.go
- Modify: tests/integration/factory_test.go
- Modify: docs/operations/storage-and-recovery.md
- Modify: docs/workflow-contract.md
- Modify: docs/how-it-works.md

**Interfaces:** Consume Task 1's current-state semantics through the existing Setup/Save/Cleanup activities. Reuse Temporal/SSH fixtures and lifecycle helpers. Adapt fixtures that seed CopyPath directly to publish complete current state. Do not change production orchestrator scheduling or add activity registrations.

- [x] Extend cross-worker restore assertions for checkouts, partial failed-step edits, receipts and exact native conversation identity. Assert current remains available after normal completion and no permanent historical generation remains after retirement.
- [x] Exercise interrupted rsync, source loss, manager restart around publication, lost Save response after worker cleanup, and repeated Save/Setup/Cleanup. Assert no mixed generation restores and business work does not repeat after confirmed Save. Update reset tests/documentation to latest-state-only semantics; earlier-phase rewind is unsupported.
- [x] Verify a tiny edit beside a large unchanged fixture transfers less than the full fixture using actual rsync statistics, shares unchanged inodes before retirement, and leaves one finalized generation. Add bounded transfer statistics only as needed; avoid timing assertions and captured-content output.
- [x] Verify success, failure and cancellation retain the latest complete manager directory, including every workspace group and native conversation. Assert no final cleanup command is scheduled, other executions survive replacement, and retirement failures leave Save successful. Preserve pending/quarantined records during transfer/retirement; keep the separate flush tests with the flush feature.
- [x] Update the existing guides: one evolving workspace; replacement after both successful/failed business work; latest-state retry; current retained after every execution outcome; nonfatal old-copy retirement failures. State that cleanup of old execution directories is a separate future scheduled-retention feature, so storage still grows with executions. Keep central history/artifact retention independent. Document the drain/new-execution cutover without claiming migration of existing histories.
- [x] Run `scripts/ci-go.sh` and `scripts/ci-integration.sh`; expect exit 0. Record actual results, separate outstanding flush work and unverified storage durability limits. Use isolated fixtures only.
- [x] Commit: `test(workspace): verify evolving workspace lifecycle`.

## Handoff

This replaces the earlier checkpoint retirement and final-cleanup proposals:
no new deletion activity, no terminal-state disposal, and no business-success
rollback policy. Keep the latest directory; scheduled retention comes later.
Implemented inline with superpowers:executing-plans on
feat/evolving-workspace-storage. Full Go/race/vet and isolated integration checks
passed, including the independent review recovery regressions. No deployment,
production deletion, or old-history migration was performed. See the
[verification record](../verification/2026-10-31-evolving-workspace-storage.md).
