# Step Visit Workspaces Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Give every configured step visit a fresh workspace, preserve that workspace across retries, and make all Git/workspace handoffs explicit.

**Architecture:** A public implementation/review operation owns a private checkout → agent → commit → push sequence, with independent activity retries. Its activities share a typed reference to the originating visit; another configured step consumes a Git revision reference and prepares its own workspace. The orchestrator follows configured routes without changing another visit's files.

**Tech Stack:** Go, Temporal Go SDK, Git CLI, existing artifact receipts and filesystem leases.

**Spec:** `docs/superpowers/specs/2026-10-18-step-visit-workspaces-design.md`

## Implementation status

Implemented. The six tasks below describe the original execution plan; verification
and followup fixes are summarized here rather than reconstructing every planning
checkbox after execution.

Approved adjustments during implementation:

- The request root contains job ID, workflow, and inputs. The software-change
  workflow declares repository/base/working branch as required inputs; the loader
  reads repository/base branch from inputs to locate the workflow YAML.
- PR candidate and summary bindings use `incoming`; explicit named-step references
  remain available when a workflow intentionally selects another source.
- Operation declarations and pure validation now live in
  `internal/contracts/operations.go`. Binding resolution and result decoding
  remain in `internal/operations`.
- Owning-package constants cover operation vocabulary, limits, configuration
  defaults, backend/environment keys, and workspace/session conventions.

Verification passed: full Go suite, internal race suite, vet, Compose validation,
and diff checks. Isolated Docker HTTP/A2A recovery, worker restart, replay, and
child-process termination tests passed before the final validation/constants
followups. Those followups passed the full Go and race suites. Review regressions
reject missing established identity metadata and candidate preparation on the
same declared base/working branch.

The user subsequently requested a PR and explicitly approved including this plan
and the accompanying design and cleanup plan.

## Global Constraints

- Each workspace identity contains job ID, owner ID, configured step ID, and visit number; exclude attempt number, pod identity, and internal phase IDs.
- Use the first 16 hexadecimal characters of SHA-256 over canonical JSON of the full workspace identity. Persist and compare the full identity.
- Storage path: `WORKSPACE_ROOT/jobs/<job>/<owner>/visits/<hash>/workspace`.
- The source checkout has one fixed location. Remove active-candidate selection and owner-wide mutable checkout/notes state.
- Implementation and review have four independently retryable private activities: checkout, agent, commit, push. Reports have no Git phases.
- Public steps exchange typed Git revision references and operation-specific results. No public local-path or shared-workspace handoff.
- Keep repository, base branch, and working branch required in the software-change workflow inputs. Keep the existing workflow wire name and add no compatibility layer.
- Keep shallow initial clones and bounded exact-SHA ancestry fetching; do not force-push or reset partial retry work.
- Preserve earlier uncommitted work and keep this spec/plan uncommitted for review. Do not commit changes during execution unless requested.
- Tasks are sequential parts of one contract change. Run their focused checks while integrating; run the full suite before completion.

## Review Focus

- A retry delivered with another visit's workspace reference must fail before opening that workspace (Tasks 1–2).
- A remote branch moving after source resolution must not change the pinned retry source (Task 2).
- A lost reply after commit/push must reconcile the same visit without rerunning the agent (Tasks 2 and 4).
- A feedback loop must use the Git revision bound by its incoming edge, including reviewer edits and CI rejection (Tasks 4–5).
- Old untracked files, dependencies, and notes must survive same-visit retries but stay absent from new visits (Tasks 1, 3, and 6).

---

## File responsibilities

- `internal/contracts/execution.go`, new `internal/contracts/workspace.go`: full visit identities, deriving workspace/phase references, and identity validation.
- `internal/contracts/agent.go`, `git.go`, `ci.go`: explicit private workspace fields, public Git source fields, and echoed CI Git references.
- `internal/workspace/manager.go`, new `paths.go`: visit hashing, directory conventions, locks, identity records, and lease paths.
- `internal/gitops/checkout.go`, `checkout_branch.go`, `materialize.go`: prepare exactly one source checkout inside an explicitly referenced visit and recover initialization.
- `internal/gitops/activity.go`, `commit.go`, `push.go`: validate explicit workspace references; keep recovery state local to that visit.
- `internal/agent/activity.go`, `implement.go`, `review.go`, `report.go`: consume pinned source/workspace inputs and keep answer/session recovery within the visit.
- New `internal/orchestrator/code_visit.go`, existing `dispatch.go`: private activity sequencing, typed handoffs, retry options, and final public exports.
- `internal/operations/*`, `internal/definition/bindings.go`: public contracts and bindings without workspace-stage dependencies.
- `cmd/worker/*`, `config/workers/*`, `config/workflows/software-change.yaml`: private checkout registration and explicit business-flow Git bindings.
- `tests/integration/factory_test.go`, `README.md`, `docs/how-it-works.md`: update path discovery, recovery checks, and current behavior documentation.

### Task 1: Visit identity and isolated workspace storage

**Files:** `internal/contracts/execution.go`; create `internal/contracts/workspace.go`; modify `internal/workspace/manager.go`, `manager_test.go`; create `internal/workspace/paths.go`.

**Interfaces:**

- `WorkspaceID` fields, in JSON encoding order: `JobID`, `OwnerID`, `StepID`, `Visit`, with tags `job_id`, `owner_id`, `step_id`, `visit`.
- `contracts.WorkspaceFor(inv Invocation, owner string) WorkspaceID` derives the logical visit identity.
- Define phase constants `PhaseCheckout`, `PhaseAgent`, `PhaseCommit`, `PhasePush` in contracts.
- `contracts.PhaseInvocation(inv Invocation, phase string) Invocation` derives a private invocation: retain other fields and use `InternalStepPrefix + hex(SHA256(stepID + NUL + phase))` for its StepID. The resulting name fits the existing 80-character limit.
- `WorkspaceID.ValidateFor(inv Invocation, owner, phase string) error` checks job, owner, visit and the expected originating/derived StepID. Agent phase uses the original StepID.
- Keep `Manager.Acquire(context.Context, contracts.WorkspaceID) (*Lease, error)`, `Lease.Path() string`, and `Lease.Close() error`; add `Lease.Dir() string` for visit-local metadata storage.

- [ ] Add the contract fields and write workspace behavior tests before changing allocation. For `{job, coder, implement, 1}`, assert the path ends in literal `jobs/job/coder/visits/1273f0d038d214f1/workspace`. Reacquiring it preserves a partial file; changing StepID, Visit, JobID, or owner selects a different identity.
- [ ] Run `go test ./internal/workspace ./internal/contracts -count=1`; observe failures in the old job/owner-only allocation.
- [ ] Implement canonical hashing and named storage constants in `paths.go`; move locks and `identity.json` into the visit directory. Validate IDs and positive visit numbers before creating paths. Compare the saved full identity and fail if established files are missing. Expose visit-local metadata through `Lease.Dir()`.
- [ ] Test tampered identity metadata, path traversal in StepID, wrong owner, same-visit lease cancellation, independent locks for different visits, and invalid private phase/workspace combinations.
- [ ] Run the focused tests until green. Review this task's diff; leave it uncommitted.

### Task 2: Prepare and publish using explicit visit references

**Files:** `internal/contracts/git.go`; `internal/gitops/activity.go`, `checkout.go`, `checkout_branch.go`, `materialize.go`, `commit.go`, `push.go`; Git activity tests.

**Interfaces:**

- Add required `Workspace WorkspaceID` to private `CheckoutInput`, `CommitInput`, and `PushInput`.
- Keep `CheckoutInput` source fields `Repository`, `BaseBranch`, `WorkingBranch`, `Candidate *CandidateRef`; remove feedback passthrough.
- Replace `CheckoutResult` with `Outcome string`, `Workspace WorkspaceID`, `Candidate CandidateRef`. Candidate is the exact prepared source, before agent edits.
- Keep the activity method signatures `Checkout(ctx, CheckoutInput)`, `Commit(ctx, CommitInput)`, `Push(ctx, PushInput)` and their existing wire names.
- `VerifyCheckout(ctx context.Context, expected contracts.CandidateRef, lease *workspace.Lease) error` verifies the pinned input at `lease.Path()` and permits partial file edits on retries.

- [ ] Add tests that prepare two visits from an explicit SHA in separate directories. Put untracked files and notes in the first; assert they are absent in the second. Advance the remote branch and verify that the supplied SHA wins.
- [ ] Run the new Git tests against existing acquisition/checkout selection and observe the failures.
- [ ] Replace `acquire(ctx, inv)` with a helper that accepts the explicit workspace and phase and validates them before acquisition. Adapt test fixtures to create one originating code invocation and derive private phase invocations using Task 1's interface.
- [ ] Prepare the repository directly at `lease.Path()`. Remove `RepositoryPath`, `CandidatePath`, `NotesPath`, candidate replacement, and the active-candidate marker. A new-branch preparation pins the resolved base SHA and expects an absent remote working branch; candidate preparation pins the supplied SHA/baseline and expects that published SHA as the remote tip.
- [ ] Persist the preparation input digest and pinned source before publishing initialized workspace state. Stage initialization within `lease.Dir()`; recover interrupted initialization from the recorded source. Reject changed inputs, missing established state, incorrect origin/branch/HEAD, or conflicting repository/branch metadata. Do not refetch/reset an established retry checkout.
- [ ] Make commit/push use only their explicit workspace reference. Move accepted Git state and intent paths under `lease.Dir()` and retain existing commit pinning, no-op handling, remote reconciliation and unexpected-edit protections.
- [ ] Exercise lost replies, missing established files, changed candidate/branch inputs, source branch movement during initialization recovery, malformed SHA/branch, and private-reference mismatch. Run `go test ./internal/gitops -count=1` until green; leave the diff uncommitted.

### Task 3: Run agents against the visit supplied by preparation

**Files:** `internal/contracts/agent.go`; `internal/agent/activity.go`, `implement.go`, `review.go`, `report.go`, `prompt.go`; agent tests.

**Interfaces:**

- Remove `AgentContext.Checkout`. Add implementation source fields `Repository`, `BaseBranch`, `WorkingBranch`; retain `Candidate *CandidateRef`.
- Add private `Workspace WorkspaceID` fields to `ImplementationInput` and `AgentReviewInput`. Their concrete inputs always contain preparation's resolved candidate.
- Keep public agent result shapes: implementation summary/message; review summary/message/decision/feedback; report summary/artifact.
- Update `CheckoutVerifier` to Task 2's exact-source signature. `Report` derives its own workspace using `WorkspaceFor(input.Invocation, owner)`.

- [ ] Replace the old same-directory-across-visits test with `TestNewAgentVisitUsesFreshWorkspace`. Prepare visit 1, inject an interruption after file edits, retry and verify preservation; prepare visit 2 from a published candidate and verify a different repo path, correct HEAD, and absence of visit 1's untracked/ignored files.
- [ ] Run the new tests and observe failure under old job/owner acquisition.
- [ ] Validate code activity workspace against the original agent invocation and verify its prepared candidate before invoking the model. Use `lease.Path()` for the repository and `lease.Dir()` for visit-local sessions, logs, accepted answers and notes. Remove discovery of current/active repositories.
- [ ] Preserve same-visit accepted-answer and completion receipts without sharing them across visits. Update the fake harness to track partial work by visit/workspace rather than a global request count.
- [ ] Test reviewer edit retry preservation, per-visit notes, exact CI/source matching, wrong workspace, deleted checkout, and report visits that have fresh empty directories and perform no Git work.
- [ ] Run `go test ./internal/agent -count=1` until green. Review the contract/fixture updates; leave them uncommitted.

### Task 4: Sequence private activities inside a logical code visit

**Files:** create `internal/orchestrator/code_visit.go`; modify `dispatch.go`, `workflow_test.go`; `internal/operations/results.go`.

**Interfaces:**

- `executeCodeVisit(ctx workflow.Context, step contracts.Step, options workflow.ActivityOptions, inv contracts.Invocation, input any, owner string) (contracts.StepResult, error)` owns the four phases. Restrict the SDK-boundary `any` to a type switch over implementation/review inputs.
- Derive workspace with `WorkspaceFor` and private phase invocations with `PhaseInvocation`; never derive workspace identity from a phase invocation.
- Activity IDs: `<step>/<visit>/checkout`, `/agent`, `/commit`, `/push`.
- Preparation returns an explicit source/workspace; inject those into the concrete agent request, then pass that same workspace into commit/push.

- [ ] Write table-driven Temporal tests for one transient failure in each phase. Expected call traces repeat only the failed phase; the new visit trace repeats all four phases with a different workspace identity. Assert every private input references the originating step and visit.
- [ ] Run `go test ./internal/orchestrator -run 'TestCodeVisit|TestAgentCompletion' -count=1` and observe failures before introducing the preparation phase.
- [ ] Extract code-visit sequencing from generic dispatch. Apply effective step attempts/timeouts separately to each phase, with heartbeat only for agent execution. Validate preparation's echoed workspace and source; validate commit/push result identity before exporting published metadata.
- [ ] Keep generic report, PR, CI and polling behavior in dispatch. Decode the agent answer before Git side effects. Continue to export candidate, commit message, working branch and accepted answer only after successful publication.
- [ ] Test exhausted/cancelled phase failure prevents later phases and routing; successful agent execution is not repeated by commit/push failure; report operations schedule only their own activity. Include an arbitrary configured next step to catch assumptions about worker or route selection.
- [ ] Run the focused orchestrator tests until green, with no new business routes. Leave the diff uncommitted.

### Task 5: Public Git contracts, bindings and example workflow

**Files:** `internal/operations/contracts.go`, `bindings.go`, tests; `internal/definition/bindings.go`, `workers.go`, tests; `internal/contracts/vocabulary.go`, `ci.go`; `internal/githubci/commit.go`, tests; `cmd/worker/config.go`, `register.go`, tests; `config/workers/{coder,reviewer}.yaml`; `config/workflows/software-change.yaml`.

**Interfaces:**

- Remove public `OperationCheckout` and its dispatch, output kind and same-worker/prior-checkout validation rules.
- Implementation requires repository, base branch and working branch bindings and permits an optional candidate binding. Review requires candidate and permits checks. Neither accepts a `checkout`/workspace binding.
- Add `Candidate CandidateRef` to `CIResult`; inspections echo the exact input candidate. Public CI outputs are candidate, checks and feedback.
- Agent workers advertise `agent.run`; its registration includes private checkout/commit/push handlers. GitHub workers retain PR/CI capabilities.

- [ ] Add public-contract tests for implementation branch inputs and optional candidate, review exact source, CI candidate passthrough, rejected workspace bindings and rejected public `git.checkout`/`git.commit`/`git.push`/`patch.export` operations.
- [ ] Run focused operation/definition tests and observe failures under the old checkout contract.
- [ ] Implement the declared fields and type checks. Remove checkout-specific graph dominator logic while retaining general binding availability/type validation. Verify an optional `incoming.candidate` is valid on the first entry and required Git references are rejected when unavailable.
- [ ] Start the template at `implement`; bind repository/base/working branch from `inputs.*`, optional candidate from `incoming.candidate`, and feedback from `incoming.feedback`. Keep implementation → PR → CI; CI pass → review, CI failure → implementation; review approval → end, rejection → implementation. Review binds the inspected candidate from CI. Remove both standalone checkout steps and the unrequested revision-checkout/final-CI additions.
- [ ] Add loop tests asserting that CI rejection passes the inspected SHA and review rejection passes the reviewer's published SHA to a fresh implementation visit. Assert checkout occurs only as each code visit's private preparation and never as an extra configured step.
- [ ] Run `go test ./internal/operations ./internal/definition ./internal/githubci ./internal/orchestrator ./cmd/worker -count=1` until green. Update source-contract fixtures where required and leave changes uncommitted.

### Task 6: Combined recovery verification and documentation

**Files:** `tests/integration/factory_test.go`, `README.md`, `docs/how-it-works.md`; affected fixtures; optionally create `internal/orchestrator/code_visit_git_test.go` for a real-Git combined regression.

**Interfaces consumed:** Task 1's workspace IDs/paths, Task 4's phase sequence, and Task 5's public Git handoffs.

- [ ] Add a real-Git combined test using distinct coder/reviewer workspace roots and the Temporal test environment. Have review edit and reject once; verify the next coder visit checks out the exact published reviewer commit in a different directory, then commits/pushes successfully. Keep same-visit retry interruption coverage in this scenario or the focused agent/Git tests.
- [ ] Update the mock integration test to locate visit workspaces using their persisted full identity, rather than the old fixed owner directory. Preserve the first-visit recovery marker across worker restart, verify the second visit uses another directory and does not inherit that marker, and run acceptance against the final implementation visit.
- [ ] Document the public Git inputs/outputs, private retryable phases, fresh-visit directory layout and per-visit notes. Remove claims that visits reuse a coder checkout, require a configured checkout predecessor, or implicitly import reviewer files. Keep wire version unchanged and preserve the removed triage/patch capabilities.
- [ ] Run `go test ./...`, `go test -race ./internal/...`, `go vet ./...`, `docker compose config --quiet`, and `git diff --check`. Require successful exits and inspect all failures before claiming completion.
- [ ] If a Docker daemon is available, run the isolated mock integration stack using README instructions; keep it separate from any live repository. Otherwise explicitly record that the Docker integration stack was not run.
- [ ] Request a fresh whole-change review against the spec and user requirements. Fix important findings and rerun affected checks. Summarize evidence, limitations and the uncommitted diff; do not commit or publish.

## Self-review

- Spec identity, storage, retry ownership and collision behavior map to Tasks 1–2.
- Explicit Git source and private phase handoffs map to Tasks 2–4.
- Public exposure reduction and configured routing map to Task 5.
- Reviewer/report isolation, actual Git handoff and integration discovery map to Tasks 3 and 6.
- Each Review Focus item has an owning test task. No migration, general engine rewrite, automatic cross-step synchronization or future triage contract is included.
