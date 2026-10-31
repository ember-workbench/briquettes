# Managed execution workspaces design

**Status:** Design approved in conversation; implementation begins with the lifecycle proof. Based on merged pull request.

[Draft implementation plan](../plans/2026-10-31-managed-workspaces.md).
Native execution was selected. Keep the proof within the agreed workspace-management scope.

## Scope

Keep business workers managed by Temporal. Add manager activities for workspace
setup, save and cleanup around existing business activities. Temporal retains
business dispatch, retries, heartbeats, timeouts, cancellation and results.
SSH is for workspace transfer and restricted filesystem controls, not task execution.

Start with one manager and its persistent volume. Use rsync in both directions.
Keep separate saved directory copies for completed steps, addressed by execution,
Temporal run and step/visit. Ordinary activity retries reuse the working directory;
a reset keeps the workspace identity while subsequent saves use its new Run ID.
No restic, object storage or separate transfer receipts. Retry a failed transfer
by running rsync again. Defer pruning saved directory copies to later work.
Worker cleanup still waits for the Save activity to succeed.

The application will enforce resets that do not go past the last successful
step. Saved-copy references must respect that reset boundary; arbitrary historical
rollback is not a requirement. Do not add a new reset API as part of workspace
management; preserve the constraint
for the application's reset feature.

## Approaches considered

- Private worker PVCs with execution-long sessions: the existing approach; not
  selected for this work because the goal is workspace handoff between workers.
- Shared NFS/RWX storage: discussed and set aside in favor of explicit transfer.
- Manager-owned directory copies with rsync: selected. Start with one manager
  volume, retain Temporal business workers, and defer object storage and pruning.

## Execution state

The workspace belongs to the execution, not a step or pod. Preserve the whole
execution state rather than constructing Git bundles:

- Checkouts, .git, uncommitted, untracked and ignored files.
- All named workspaces that steps can reference locally.
- Native agent conversation homes, IDs and identity manifests.
- Existing accepted-answer receipts, Git recovery records and report artifacts.
- Existing agent capture originals and pending delivery records.

Existing business receipts remain; this proposal does not introduce a second
transfer-receipt system. Receipts and pending output currently stored outside
the execution directory must be included without copying another execution's
state. Keep native paths compatible so conversations resume on another worker.
Deployment credentials, SSH keys, transient sockets and process ownership are
not saved workspace state.

Broader step/worker log retention belongs in a separate follow-up ticket. Existing
agent capture is not comprehensive logging; preserve its current behavior here.

## Lifecycle

```text
Create a short-lived Temporal session for this workspace step
Worker identity activity in the session: return the assigned worker address
Manager Setup activity outside the session: prepare that worker's execution directory
Existing business activity: run on that worker within the session
Manager Save activity: rsync the stopped workspace back to the manager
Manager Cleanup activity: remove the working copy after successful Save
Complete the session before starting the next step
```

Each manager activity retries independently through Temporal. A failed Save
retries rsync without rerunning completed business work. A failed Cleanup does
not repeat the task or Save. Native business retries use their prepared files.
After terminal business failure, preserve available stopped state before cleanup.
Do not erase the only recoverable copy if collection fails.

The source must be quiescent during final collection. Worker assignments must
not overlap restore or collection with another task's writes. Temporal chooses the business worker through a short-lived session. A worker
identity activity returns its transfer address; manager activities run outside
that session on the manager queue. Wait for Setup, business work, Save and Cleanup
in order, then complete the session. The next step creates a new session. The
manager never selects or reserves a worker. Do not add ownership markers or a
custom scheduler to duplicate this sequential lifecycle.

## Deployment

Use workers without PVCs for the first version. A Kubernetes StatefulSet with a
headless Service supplies stable addresses without volume claim templates.
Compose uses explicitly named workers/helper pairs sharing common configuration,
with isolated local working directories. Only the manager gets durable storage.

Worker-local emptyDir survives a container restart in the same pod, but not pod
replacement. Saved state remains on the manager. Uncollected work may be lost
when a worker pod disappears. Planned rollouts must allow collection before
replacement; normal Kubernetes rolling updates alone do not ensure this.

Package restricted rsync/SSH access and easy key setup in Compose and Kubernetes.
Workers do not get manager storage credentials, Docker sockets or Kubernetes
permissions. Preserve existing model/tool access and API output publication.

Generate SSH key material once and retain it in dedicated Compose control volumes
or mounted Kubernetes Secrets, outside all execution directories and agent mounts.
Kubernetes setup only generates local files for the existing secret/GitOps process.
No bootstrap service account, secret-creation role, or Kubernetes API access is
introduced. Runtime services only read the mounted key material.

The old homelab StatefulSet/PVC pull request stays closed. Adopt merged pull request's main
release separately before the later managed-workspace deployment. Cluster and
secret-store restrictions in homelab AGENTS.md continue to apply.

## Saved directory copies

Rsync collects a stopped step into its own destination directory. A retry of that
Save uses the same destination and source; it does not make another historical
copy merely because the transfer retried. The workflow records the completed copy
reference before proceeding. Never restore an incomplete transfer.

On reset, restore the explicitly selected pre-step copy into a clean working
directory, including matching conversations and existing business receipts.
Files from a later attempt must not remain in that working directory. Keep old
saved copies for inspection; do not automatically select one by modification time.
Pruning/retention of saved copies is deferred.

## Lifecycle proof findings

The first implementation proof runs two native Temporal workers with separate
filesystems and restricted SSH helpers. It establishes these boundaries:

- Setup returns a physical Target (ID, queue, SSH endpoint and process generation).
  The normal business activity runs on that native Temporal queue. Save and
  Cleanup use the same target. No business task is invoked through SSH.
- Native business retries use the prepared directory and their existing policy.
  A missing/stopped worker reaches the configured Temporal deadline. This proof
  does not provide automatic mid-activity migration to a different worker.
- A separate helper collects files after the business worker process dies, while
  its local volume still exists. Whole-pod loss can still destroy uncollected files.
- A real rsync interruption is retried against the same destination without
  another business invocation. Only a successful Save result supplies a copy
  reference to later workflow work; an incomplete copy is not a restore input.
- After terminal Save failure, a Temporal reset at the workflow-task boundary
  before Save repeats collection and cleanup while preserving the recorded
  business result. This is covered directly with the Temporal reset API; adding
  an application reset endpoint remains separate work.
- Task failure propagates normally after collection. If task and collection both
  fail, preserve the original SDK task error classification; collection failure
  remains visible in its own activity history and logs.

The proof is not production integration: short-lived session integration, execution-state path
changes and the central workspace-declaration hook remain subsequent tasks.
It adds no reservation journal, transfer receipt system or remote task protocol.

## Acceptance

Real Temporal and rsync/SSH tests must prove correct target routing, independent
manager retries, safe cleanup, worker handoff, exact conversation continuation,
retained business receipts and pending output delivery. Preserve live dashboard
behavior. Verify saved-copy restoration within the application reset boundary.
Use existing integration fixtures and CI scripts.

## Confirmed implementation constraints

The short-lived per-step session approach was selected in conversation. Replace
execution-long affinity with per-step affinity; do not remove all sessions.
Move the existing capture outbox into execution-scoped transferable storage while
preserving the existing Sender, retries, acknowledgements and worker-wide quota.
No capture delivery redesign or per-execution quota. Backwards compatibility with
old worker storage/history is not required for this change.

Per-step exclusivity was explicitly selected: set the native session limit to one
per workspace worker, in addition to the existing one-business-activity limit.
Hold that session through Setup, business activity retries, Save and Cleanup.
Different flows can interleave between step runs. There is no custom admission
scheduler or reservation store.

The manager has no configured worker inventory and no JSON configuration file.
Use the Target reported by the session-assigned worker, verify its runtime
identity over SSH, and use ordinary environment settings for store/key paths.
The first cut keeps current Temporal network/authorization boundaries; stronger
agent control-plane isolation was explicitly deferred by the user.
Homelab implementation is paused until the application PR is finished.
