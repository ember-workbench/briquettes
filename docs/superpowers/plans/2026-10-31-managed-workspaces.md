# Managed Execution Workspaces Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Status:** Application first cut implemented. Native CLI handoff and focused checks pass; final full verification and independent review are in progress. Homelab work is deferred until the application PR is finished.

**Goal:** Add workspace setup, save and cleanup activities while retaining existing Temporal business workers.

**Architecture:** One manager owns persistent execution directories and initiates rsync over restricted SSH. Temporal sequences manager activities and existing business activities. Workers have local storage without PVCs.

**Tech Stack:** Existing Go and Temporal SDK, rsync/SSH, Docker Compose and Kubernetes/Flux.

**Spec:** [Managed execution workspaces design](../specs/2026-10-31-managed-workspaces-design.md).

## Global Constraints

- Business workers continue polling Temporal. Keep SDK retries, heartbeat, cancellation and results. One native session per workspace worker makes each step run exclusive through Setup/Save/Cleanup; flows interleave between steps.
- No SSH task execution, new transfer receipts, restic, object storage, manager scheduler or custom retry engine. Keep saved steps as directory copies; defer pruning them.
- Preserve the whole execution state, native conversations, existing business receipts and existing agent capture/pending delivery. General step/worker log retention is a separate follow-up.
- Application resets enforce the last-successful-step boundary. Saved-copy references use execution/Temporal run/step/visit; ordinary activity retries reuse the working directory.
- Cleanup follows successful Save. Do not delete the only recoverable copy on failure.
- SSH setup has no service role, secret-creation permission or Kubernetes API access. Generate keys locally; provision through existing secret/GitOps setup and mount them outside agent/workspace directories.
- Keep implementation on a new semantic branch from updated main; homelab deployment changes use a separate PR. pull request stays closed.

## Review Focus

- Setup and business work must reach the same worker/lifetime.
- Save retries must not repeat completed business work.
- Failed collection must not authorize cleanup or restoration of an incomplete copy.
- Conversation state, receipts and pending output must move with the checkout.
- Worker replacement and application resets must follow the proved recovery contract.

### Task 1: Prove the lifecycle with two real workers

**Files:** `internal/workflows/workspaceflow/{contract,lifecycle,lifecycle_test}.go`,
`tests/integration/managed_workspace_test.go`, `tests/fixtures/managedworkspace/`,
`tests/ci/{compose.yaml,Dockerfile}` and the integration target in `Dockerfile`.

**Interfaces:** `workspaceflow.Execute(ctx, Request, func(workflow.Context, Target)
(steps.Result, error)) (Result, error)` sequences manager Setup/Save/Cleanup
around an unchanged native Temporal activity callback. `SetupInput` carries the
logical invocation, group, named directories and optional source `CopyRef`.
`Target` carries physical ID, queue, endpoint and generation. `SaveInput` adds
the Temporal Run ID. `Result` carries the original output and saved reference.

- [x] Watch lifecycle unit tests fail before implementing the common boundary.
- [x] Prove native queue targeting and cross-worker file handoff without sessions.
- [x] Prove normal SDK retries, terminal failure collection and finite missing-worker failure.
- [x] Interrupt real rsync after partial-file creation; retry without repeating business work.
- [x] Stop the worker process and collect through the separate helper.
- [x] Reject SSH shell/task execution and verify client keys are absent from business workers.
- [x] Reset terminal collection failure at Save; preserve business results and use the new Run ID for the saved copy.
- [x] Verify cancellation collection and original task-error classification when collection also fails.
- [x] Complete full Go/race/vet verification; real Compose proof includes multi-step reset replay.

**Verification:** `go test ./internal/workflows/workspaceflow -count=1` and
`scripts/ci-integration.sh`. The isolated integration proof names tests with
`TestManagedWorkspace`; they also run in the existing integration CI suite.
**Expected:** green suites; task work is always a native Temporal activity.
**Commit:** `feat(workspaces): prove managed lifecycle with native Temporal workers`.

**Ruling:** keep normal Temporal retry/deadline behavior on the selected target;
this first version does not invent automatic mid-activity reallocation. Explicit
reset/recovery reruns manager setup or collection as appropriate. Successfully
saved references in Temporal history distinguish complete copies from transfers
that have not finished; no additional transfer-receipt subsystem is required.

### Task 2: Make execution state transferable

**Files:** `internal/workspace/`, `internal/artifact/receipt.go`, `internal/capture/`, `internal/agent/sessions/`, `internal/workflows/agentinvocation/briquettes.go`, `cmd/worker/{config,capture}.go`.

- [x] Add an integration inventory covering multiple workspaces, .git, dirty/untracked/ignored files, native homes/IDs, accepted answers, Git intents and pending output.
- [x] Move receipts/outbox files into execution scope; keep the existing Sender, delivery retries, acknowledgements and worker-wide quota. Do not add a new delivery loop or per-execution quota.
- [x] Preserve paths and permissions across workers; exclude deployment/control credentials and transient ownership.
- [x] Prove mock and pinned Codex/Claude conversation continuation across workers with controlled provider stubs. Preserve current live capture and report publication.

### Task 3: Implement manager activities and transfer packaging

**Files:** New `cmd/workspace-manager/` and `internal/workspacemanager/`; a narrow rsync adapter; restricted SSH helper configuration; `Dockerfile` and Compose files.

- [x] Implement typed Setup, Save and Cleanup activities using the contracts proved in step 1. Use package-owned constants, contexts and bounded I/O.
- [x] Save completed steps to separate execution/run/step/visit directories on the manager volume. A Save retry rsyncs to the same destination. Use Temporal ordering; add no separate transfer receipt subsystem or automatic saved-copy deletion.
- [x] Restore an explicit copy into a clean working directory so later files and completion receipts cannot leak into a retried step. Native activity retries keep using their current working files.
- [x] Implement reviewed incomplete-transfer handling and collection recovery. Retain worker files on failed Save and make Cleanup scoped and repeatable.
- [x] Package non-root restricted SSH/rsync and automatic Compose key setup. Isolate manager keys/helper control files from agents and isolate worker files from other workers.
- [x] Test manager restart, partial transfer, lost replies, unsafe paths, cancellation and retained failed work with real SSH/rsync. Wait for Cleanup before advancing; no ownership-marker mechanism.

### Task 4: Integrate with existing Temporal workflows

**Files:** `internal/workflows/orchestrator/`, workspace step executors and scheduling, `internal/worker/`, composition roots, phase metadata and existing history/presentation modules.

- [x] Wrap workspace business activities with Setup, Save and Cleanup. Pass physical placement without changing logical invocation identity or receipt matching.
- [x] Keep non-workspace GitHub activities unchanged. Preserve native business retry budgets and deadlines.
- [x] Collect available state after terminal business failure; keep manager retries independent of task execution.
- [x] Replace execution-long sessions with short-lived sessions per workspace step. Temporal assigns the worker; a session-bound identity activity supplies its transfer address. Manager activities run outside the session. Preserve native agent conversations.
- [x] Keep infrastructure activities out of business visit counts, and do not present durable completion before Save succeeds.
- [x] Verify the application's reset boundary and saved-copy restoration using real Temporal resets.

### Task 5: Finish Compose and application documentation

**Files:** Existing Compose/CI files and README; `docs/how-it-works.md`,
`docs/workflow-contract.md`, `docs/events.md`, `docs/operations/storage-and-recovery.md`.

- [x] Add one manager volume and four individually addressable isolated workers in Compose. Container packaging files stay under `docker/`; no manager JSON inventory or factory-config additions.
- [x] Document bootstrap, per-step exclusivity, independent manager retries, saved copies, reset constraints, source retention and worker-pod storage loss.
- [x] Preserve existing capture Sender, retry/acknowledgement behavior and worker-wide quota while moving its files into execution scope.
- [x] Document the accepted first-cut limitation: stronger agent/Temporal control-plane isolation is follow-up work.
- [ ] Finish full Go/race/vet, Compose integration, dashboard, generation and diff checks, then the independent branch review.

### Deferred: homelab rollout

The user explicitly requested finishing the application PR before continuing
homelab work. Local manifest drafts remain uncommitted; no cluster access,
secret-store access, deployment, homelab commit or PR is part of this first-cut
handoff. The requested removal of the draft manager JSON/ConfigMap is applied.
A later deployment uses worker StatefulSet/headless Service and emptyDir, manager
PVC, mounted SSH secrets and the same images tested here. pull request remains closed.

## Review and execution handoff

The design and native execution are approved. Use the Task 1 interfaces and
proof findings to refine subsequent task steps without changing the agreed scope.
Keep new decisions explicit; managers manage files, while Temporal manages work.

The production orchestrator now uses the manager lifecycle with one short-lived
exclusive session per workspace step. Homelab rollout is deferred; this branch
has not been deployed.
