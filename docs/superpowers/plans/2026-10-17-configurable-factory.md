# Configurable Factory Implementation Plan

**Final scope amendment (user-approved):** Remove the original PoC pipeline;
there are no pre-v1 jobs requiring compatibility. This supersedes all legacy
retention/adapters/profile/replay instructions below. The sole workflow is
`FactoryWorkflowV1`. The sample is now `tests/fixtures/slug-project`, used only
by mock integration. Root tests exclude its deliberately unfinished nested module;
acceptance runs on the generated candidate. Shared process supervision now lives
in `internal/process`, and safe file copying in `internal/filetree`.


> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Run supplied serial YAML workflows on Temporal with reusable personas, bounded revisions, durable step outputs, private persistent workspaces, and GitHub CI inspection through `gh`.

**Architecture:** Keep API ingress, workflow interpretation, and activity execution in separate executables. Decode YAML once at submission, persist a normalized snapshot, and execute typed activities selected by explicit operations. Workers own files and tools; the orchestrator owns routes, visit counts, retry settings, and durable polling timers.

**Tech Stack:** Go (module floor 1.26), existing Temporal Go SDK, existing A2A Go SDK, `gopkg.in/yaml.v3`, Git CLI, GitHub CLI, existing Codex/Claude adapters, Docker Compose for the local demonstration.

**Spec:** [Factory design](../specs/2026-10-17-configurable-factory-design.md), [workflow contract](../specs/2026-10-17-workflow-contract.md), and [approved example](../../../config/workflows/software-change.yaml). Read all three before execution.

## Global Constraints

- Build directly on the Temporal Go SDK, without Zigflow.
- Keep separate API, orchestrator, and worker entry points; no combined service-role dispatcher.
- No Kubernetes API integration, resource provisioning, parallel steps, general expression language, or resumed agent sessions.
- Workspace identity is `(job ID, persona ID)`; retries and revisions preserve partial files.
- Only `agent.run` launches a harness. Ordinary activities need no persona or model configuration.
- Keep canonical GitHub HTTPS remotes; deployment supplies Git proxy rewriting and the intentional model gateway configuration.
- Workflow configuration cannot grant credentials, tools, or network permissions.
- The operator owns enforced agent access restrictions. Commit/push and eventual PR creation run through ordinary activities, consuming durable outputs rather than agent-generated commands.
- Default step settings: execution timeout 15m, schedule-to-close timeout 45m, 2 attempts, 1 visit, limit outcome `end:changes_requested`.
- Attempts are 1–10; visits are 1–100; at most 100 steps per definition.
- Default limits: 256 KiB per YAML file, 1 MiB per resolved definition/descriptor snapshot, 16 KiB per submitted string input, 64 KiB per resolved activity result.
- CI example: workflow `ci.yml`, event `push`, required job `test`, activity timeout 1m, schedule timeout 5m, poll interval 30s, overall wait 30m.
- Preserve old workflow/activity registrations for existing histories. New executions use `FactoryWorkflowV1`.
- Use concrete operation messages and direct Go control flow. Restrict dynamic maps/JSON to configuration, bindings, and the workflow reporting boundary.
- Each task has its own failing-test/pass cycle and focused commit. Do not add another scheduler, broad process framework, or speculative plugin system.

## Review Focus

- Duplicate YAML keys, multiple documents, aliases, and unknown fields must not create ambiguous accepted workflows (Task 1).
- Optional Trollee URLs and feedback defaults must not become invented data or stale rejection feedback (Tasks 2, 8).
- A lost activity reply after a side effect must not repeat an agent invocation, create another commit, or push a different ref (Tasks 4, 6, 8).
- A timed-out or cancelled invocation must not overlap a replacement writer or leave a child process editing files (Tasks 5, 7).
- A successful run for another commit/workflow/attempt must never satisfy this candidate's CI step; API outages must not trigger code revision (Tasks 3, 9).

## File and Dependency Map

| Location | Responsibility |
| --- | --- |
| `internal/contracts/{definition,execution,agent,git,ci}.go` | Data-only normalized definitions and typed wire messages; keep legacy contracts intact |
| `internal/definition/` | YAML decoding, catalog loading, reference/graph validation, input defaults, snapshot hashing |
| `internal/operations/` | Explicit typed operation contracts, binding resolution, activity-name selection, result export/validation |
| `internal/orchestrator/{configured,poll,dispatch}.go` | Serial Temporal workflow and polling; retain legacy `workflow.go` |
| `internal/artifact/` | Immutable file storage, digest checks, portable archives, completion receipts |
| `internal/workspace/{manager,lock}.go` | Persistent job/persona directory identity and exclusive ownership; retain legacy copy helper |
| `internal/gitops/` | Prepare, commit, push, optional patch export; no model calls |
| `internal/harness/` | Native CLI adaptation, isolated invocation configuration, subprocess lifetime |
| `internal/agent/` | Agent activity inputs, prompt composition, response checking, checkpoint publication |
| `internal/githubci/` | Short `gh` inspections and CI status normalization; no polling sleeps |
| `internal/api/` | Shared submission/status/cancellation boundary and HTTP/A2A translation |
| `cmd/worker/` | One configurable activity-worker executable, with only its permitted registrations |
| `config/` | Workflow examples and public worker/persona descriptors; no secret values |

Dependency rule: definition/operation metadata may import contracts, but must not import activity implementations. The orchestrator imports contracts and operation metadata, not agent/Git/CI implementations. Workers do not import the API or orchestrator. Only entry points compose implementations.

## Task 1: Load Strict Workflow and Descriptor Catalogs

**Files:** Create `internal/contracts/definition.go`, `internal/contracts/execution.go`, `internal/definition/{load,validate,catalog}.go`, `internal/definition/load_test.go`; modify `go.mod` only to mark the existing YAML dependency direct.

**Interfaces:**
- `contracts.Definition`, `Step`, `Binding`, `InputDeclaration`, `StepPolicy`, `PollPolicy`, `WorkerDescriptor`, and `PersonaDescriptor` mirror the approved contract's fields.
- Binding literal/default values use `json.RawMessage`; normalized definitions contain no `yaml.Node` or SDK types.
- `definition.Parse(data []byte) (contracts.Definition, error)`.
- `definition.Load(workflowDir, workerDir, personaDir string) (*definition.Catalog, error)`.
- `(*Catalog).Workflow(name string) (contracts.Definition, bool)`; descriptor lookup stays inside the catalog.

- [ ] **Write failing tests:** `TestParseApprovedExample` asserts schema 1, six steps, `github.ci.inspect` on worker `github`, and two `agent.run` steps. `TestRejectAmbiguousYAML` covers duplicate keys, aliases/anchors, multiple documents, unknown fields, and data over 256 KiB. `TestCatalogRejectsDuplicateNames` asserts a filename cannot silently override another workflow/worker/persona ID.

  Core assertions in `TestParseApprovedExample`:
  ```go
  require.Equal(t, 1, definition.SchemaVersion)
  require.Len(t, definition.Steps, 6)
  require.Equal(t, "github.ci.inspect", definition.Steps[4].Operation)
  require.Equal(t, "github", definition.Steps[4].Worker)
  ```
- [ ] **Run:** `go test ./internal/definition -run 'TestParse|TestReject|TestCatalog' -v`; expect missing types/functions before implementation.
- [ ] **Implement:** bounded reads and `yaml.v3` node decoding with strict known fields; reject unsupported alias/multidocument forms. Resolve relative persona instruction files under the configured persona directory, reject escapes/symlinks, and store text in the public descriptor. Keep private harness settings out of that descriptor.
- [ ] **Verify:** the same command passes; `go test ./internal/contracts ./internal/definition` passes.
- [ ] **Commit:** `feat: load strict workflow and worker configuration`.

## Task 2: Validate Bindings and Produce Immutable Submission Snapshots

**Files:** Create `internal/contracts/{agent,git,ci}.go`, `internal/operations/{contracts,bindings,results}.go`, `internal/operations/bindings_test.go`, `internal/definition/{resolve,resolve_test}.go`; modify `internal/contracts/temporal.go` additively.

**Interfaces:**
- Add typed inputs/results for prepare, implementation, review, report, commit, export, push, and CI inspection. Each input embeds `Invocation{JobID,StepID,Visit,WorkerID,WorkerRevision,WorkflowDigest}`; only agent inputs include persona identity/revision and resolved instructions.
- `ImplementationResult` exports `Summary`, `CommitMessage`, and `Checkpoint`; `CommitInput` includes `Checkpoint` and `CommitMessage`. Messages are required nonblank UTF-8 text, at most 8 KiB, without NUL bytes; multiline text is permitted.
- `contracts.ArtifactRef`, `WorkspaceID`, `Candidate`, and `CICheckReport` follow the shared-type table in the contract. A candidate carries a portable Git artifact, never a producer-local path.
- `contracts.StepResult{Outcome string, Exports map[string]json.RawMessage}` is the graph/reporting boundary, not the internal Git/harness domain model.
- `BindingState` contains `Inputs map[string]string`, `Incoming StepResult`, `Outputs map[string]StepResult`, and the pinned worker/persona descriptor maps. Agent prompt types are `AgentContext{PersonaInstructions,Instructions,Task,IssueURL,Feedback string; Candidate *Candidate; Checks *CICheckReport}` and `InvocationContext{Workspace string; Visit,Attempt int; ResultContract string}`; paths in runtime prompt context are not serialized artifact identities.
- `operations.BuildInput(step contracts.Step, invocation contracts.Invocation, state contracts.BindingState) (activityName string, input any, err error)` returns a concrete typed input through Temporal's SDK argument boundary.
- `operations.DecodeResult(step contracts.Step, raw json.RawMessage) (contracts.StepResult, error)` validates the concrete operation response and exports known fields explicitly.
- `(*Catalog).Resolve(jobID, workflow string, inputs map[string]string) (contracts.Execution, error)` resolves defaults, descriptors, static binding checks, and a stable SHA-256 digest.

- [ ] **Write failing tests:** assert absent `working_branch` resolves to `factory/fix-slugify`; absent issue URL binds to `""` only where declared; incorrect URL/branch/type, unknown input, missing required data, missing routes, mismatched worker/persona revision/capability, and unsafe numeric bounds are rejected. Assert changing a source definition does not mutate an already resolved execution. Assert both checks and review can supply `incoming.feedback`, while prepare supplies its declared empty default.

  `TestResolveJobDefaults` and `TestIncomingFeedback` must include:
  ```go
  require.Equal(t, "factory/fix-slugify", execution.Inputs["working_branch"])
  require.Equal(t, "", firstImplementation.Feedback)
  require.Equal(t, "test failed: see CI run", nextImplementation.Feedback)
  ```
- [ ] **Run:** `go test ./internal/definition ./internal/operations -v`; expect missing resolver/operation functions.
- [ ] **Implement:** explicit operation metadata and switches, no reflection. Validate reference availability on reachable paths using finite fixed-point definite-output analysis; loop paths do not establish availability on first entry. Validate literal/default types separately from source availability. Normalize in deterministic field/order form before hashing; enforce 1 MiB snapshot and 16 KiB string-input limits. Export no secrets.
- [ ] **Verify:** both packages pass; a wrong-type default fails even when a source is optional; old contracts still compile unchanged.
- [ ] **Commit:** `feat: resolve typed workflow inputs and snapshots`.

## Task 3: Execute Serial Steps, Bounded Revisions, and Durable Polls

**Files:** Create `internal/orchestrator/{configured,dispatch,poll}.go`, `internal/orchestrator/configured_test.go`; modify `cmd/orchestrator/main.go` additively.

**Interfaces:**
- `orchestrator.ConfiguredWorkflow(ctx workflow.Context, execution contracts.Execution) (contracts.ExecutionResult, error)` registers as `FactoryWorkflowV1` alongside existing `Workflow`.
- `ExecutionResult` contains terminal outcome and ordered visit history; `ExecutionProgress` contains workflow/digest, step, worker, optional persona, and visit. Use the existing query name for each workflow's own handler.
- Activity names are stable versioned constants in contracts; dispatch calls Task 2's `BuildInput` and `DecodeResult`.

- [ ] **Write failing Temporal tests:** call order `prepare,implement,commit,push,checks,review`; failed CI/review routes only to implement; third rejected revision terminates `changes_requested` without a fourth agent call. A transient push error retries push, with implementation call count remaining 1. Pending CI twice then pass keeps checks visit at 1 and creates durable 30s timers. No run for 30m fails at checks, not implementation. Another job remains schedulable while the first waits.

  `TestConfiguredPushRetry` and `TestConfiguredPolling` must include:
  ```go
  require.Equal(t, 1, implementationCalls)
  require.Equal(t, 2, pushAttempts)
  require.Equal(t, 1, completedChecksVisit)
  require.Equal(t, 3, ciPollCalls)
  ```
- [ ] **Run:** `go test ./internal/orchestrator -run TestConfigured -v`; expect missing workflow.
- [ ] **Implement:** await one activity at a time; keep visit counters, latest typed exports, incoming result, and history in workflow-local state. Stable activity IDs include step/visit/poll index, never activity attempt. Use `workflow.Now` and `workflow.Sleep`; clamp activity timeouts and timers to the polling deadline. Poll retries retain inputs; pending responses do not finish a visit. Reject unknown outcomes and results over 64 KiB. Set no automatic whole-workflow retry policy.
- [ ] **Verify:** Temporal time-skipping tests pass, including cancellation during a timer and schedule timeout when no worker responds. Legacy workflow code and activity names are unchanged.
- [ ] **Commit:** `feat: execute serial workflows with bounded revisions and polling`.

## Task 4: Store Immutable Artifacts and Reconcile Completion Receipts

**Files:** Create `internal/artifact/{store,archive,receipt}.go` and corresponding `_test.go` files.

**Interfaces:**
- `artifact.New(root string) (*artifact.Store, error)`.
- `(*Store).Put(ctx context.Context, jobID, mediaType string, source io.Reader) (contracts.ArtifactRef, error)` and `Open(ctx context.Context, jobID string, ref contracts.ArtifactRef) (io.ReadCloser, error)`.
- `(*Store).Snapshot(ctx context.Context, jobID, workspace string) (contracts.ArtifactRef, error)` and `Restore(ctx context.Context, jobID string, ref contracts.ArtifactRef, destination string) error`.
- `LoadReceipt(ctx context.Context, invocation contracts.Invocation, inputDigest string, out any) (bool,error)` and `SaveReceipt(ctx context.Context, invocation contracts.Invocation, inputDigest string, result any) error` on `Store`. JSON conversion is confined to this receipt boundary.
- `artifact.InputDigest(input any) (string,error)` hashes canonical JSON of the concrete input; receipt identity includes invocation plus that digest, not just a job or step name.

- [ ] **Write failing tests:** identical bytes yield identical digests; tampering fails on read; another job cannot open a private ref; `../`, symlink/hardlink/device archive entries are rejected; `.git`, session homes, and harness logs do not enter file checkpoints. Simulate a receipt write interrupted before rename: no completed receipt is visible. Reusing an invocation with a different input digest errors.

  `TestArtifactIntegrityAndOwnership` must include:
  ```go
  require.Equal(t, first.Digest, second.Digest)
  require.Error(t, tamperedReadError)
  require.Error(t, otherJobReadError)
  ```
- [ ] **Run:** `go test ./internal/artifact -v`; expect package/functions missing.
- [ ] **Implement:** opaque IDs, per-job manifests, SHA-256 verification, same-filesystem temporary writes, file sync, atomic rename and directory sync. Keep immutable files and trusted receipts outside agent workspaces. Exclude harness/session metadata by construction, not filename guessing; only snapshot the designated repository subtree. Artifact extraction never follows links outside destination.
- [ ] **Verify:** tests pass with temporary directories; no producer absolute path appears in serialized references.
- [ ] **Commit:** `feat: persist immutable checkpoints and completion receipts`.

## Task 5: Reopen Persona Workspaces With Exclusive Ownership

**Files:** Create `internal/workspace/{manager,lock}.go`, `internal/workspace/manager_test.go`, platform lock implementation/test files for Linux and Darwin; keep `copy.go` for legacy activities.

**Interfaces:**
- `workspace.New(root, owner string) (*workspace.Manager,error)`.
- `(*Manager).Acquire(ctx context.Context, id contracts.WorkspaceID) (*workspace.Lease,error)`; `Lease.Path() string`, `Lease.Close() error`.
- Owner mismatch, invalid IDs, missing required established workspace state, and cancellation return explicit errors. Runtime profile supplies the single allowed workspace owner.

- [ ] **Write failing tests:** reacquiring preserves a marker and partial edits; two different jobs have different paths; cancellation while waiting does not acquire a lock; a competing writer cannot enter until the lease is released; owner mismatch/path traversal fails.

  `TestWorkspaceRetryPreservesFiles` and `TestWorkspaceWaitCancellation` must include:
  ```go
  require.Equal(t, originalPath, reopened.Path())
  require.Equal(t, "unfinished change", string(partialFile))
  require.ErrorIs(t, acquireError, context.Canceled)
  ```
- [ ] **Run:** `go test ./internal/workspace -v`; expect missing manager/lease.
- [ ] **Implement:** job/persona directories with stable identity metadata, OS-backed advisory locks held for the operation's lifetime, and context-aware acquisition. Never delete/recreate an established workspace on retry. State preparation is explicit; do not mistake a missing previously initialized repository for a fresh job. Deployment remains responsible for fencing across independent storage mounts.
- [ ] **Verify:** tests pass under `go test -race ./internal/workspace`; verify both Linux build and host-platform implementation compile.
- [ ] **Commit:** `feat: preserve and serialize persona workspaces`.

## Task 6: Execute Mechanical Git Operations Without Agents

**Files:** Create `internal/gitops/{activity,prepare,commit,push,patch,command}.go`, `internal/gitops/activity_test.go`.

**Interfaces:**
- `gitops.Activities{Workspaces *workspace.Manager, Artifacts *artifact.Store}`.
- `Prepare(context.Context, contracts.PrepareInput) (contracts.PrepareResult,error)`; similarly `Commit`, `Push`, and `ExportPatch` use their concrete input/result types from Task 2.
- Production command execution uses direct argv and `exec.CommandContext`; tests use local temporary bare repositories. Repository policy is enforced before command invocation; local remotes are allowed only through an explicitly test-local policy fixture.

- [ ] **Write failing tests:** prepare records base commit and creates `factory/<job-id>`; retry preserves edits and recorded baseline; working branch cannot equal base. Committing one checkpoint twice returns the same commit despite a lost activity reply. A multiline proposed message is preserved exactly; shell metacharacters/leading dashes remain text and do not execute commands. Reject blank, invalid UTF-8, NUL-containing, and over-8-KiB messages. Changing a message for a completed invocation fails digest validation. Portable Git artifacts reconstruct candidate/base commits in another directory. Retried push finds the intended remote ref; unexpected ref movement fails rather than force-pushing. Push never invokes a harness or exports a patch implicitly.

  `TestCommitLostReply` and `TestPushLostReply` must include:
  ```go
  require.Equal(t, first.Candidate.Commit, retried.Candidate.Commit)
  require.Equal(t, intendedCommit, remoteBranchCommit)
  require.Equal(t, 1, candidateCommitCount)
  ```
- [ ] **Run:** `go test ./internal/gitops -v`; expect missing activities.
- [ ] **Implement:** job branch naming occurs before agent invocation. Initialize the branch once; fetch/read exact refs without pulling/resetting partial edits. Commit the checkpoint after validating its job/owner/baseline and proposed message; pass the exact message through a worker-owned file with direct Git argv, using trusted author/committer identity. Use immutable Git bundle artifacts for transport. Reconcile recorded/prepared commit identity before creating a commit. Preflight the expected remote tip, push an exact candidate refspec through ordinary non-force Git push, and reconcile the remote after acceptance/rejection; never delete/base/force-update refs. Unexpected divergent movement must fail. Publish receipts for all completed local operations. Export remains an optional separate operation.
- [ ] **Verify:** tests pass entirely offline using local repositories; simulate interruption after local commit and remote update but before receipt/result reporting. Assert no second commit and no second implementation call.
- [ ] **Commit:** `feat: prepare commit and push candidates as ordinary activities`.

## Task 7: Isolate Harness Sessions and Supervise Their Processes

**Files:** Modify `internal/harness/{briquettes,codex,claude,config,mock}.go`; create `internal/harness/{session,process}.go`, native result-schema files, and focused `_test.go` files. Keep legacy `Code` and `Review` entry points functioning.

**Interfaces:**
- Add `(*harness.Briquettes).Run(ctx context.Context, request harness.Request) (string,error)` for a fresh raw invocation with an explicit response schema.
- Extend `Request` with `SessionDir`, `ResultSchema`, and resolved tool-access mode; `Repo`, `Prompt`, and `LogPath` remain explicit. `Config` supplies only the worker's approved native profile and credentials.
- Put subprocess control inside harness ownership, not a new generic process service. `Code`/`Review` remain small compatibility adapters to the common native invocation.

- [ ] **Write failing tests:** two invocations receive distinct session homes; no prior history/config is loaded; only approved environment values are inherited. Codex retains ephemeral execution and the configured gateway; Claude retains no-session persistence. Both receive the requested response schema. Cancel a fake CLI that spawns a writing child: both processes stop before the invocation returns and before a replacement obtains workspace ownership.

  `TestFreshSession` and `TestCancelStopsProcessTree` must include:
  ```go
  require.NotEqual(t, firstSession, secondSession)
  require.False(t, childStillAlive)
  require.ErrorIs(t, invocationError, context.Canceled)
  ```
- [ ] **Run:** `go test ./internal/harness -v`; expect the new briquettes/session behavior to fail.
- [ ] **Implement:** construct fresh private native homes/config per call, copy only approved read-only settings, and explicitly pass required gateway credentials. Use argv, not a shell. Keep logs outside the repository. Supervise a process group and kill/reap descendants on cancellation/deadline; leave no writer before releasing the activity's lease. Normal worker crash recovery requires the deployment to terminate the invocation container/process boundary; do not promise safety from a lease timeout alone. Add Linux container verification for that boundary in Task 11.
- [ ] **Verify:** fake-CLI tests and legacy adapter tests pass without model calls; `go test -race ./internal/harness` passes. Verify child termination using a liveness assertion, not just absence of recent writes.
- [ ] **Commit:** `feat: run isolated fresh agent sessions with bounded subprocess lifetime`.

## Task 8: Run Personas With Explicit Prompts and Durable Agent Outputs

**Files:** Create `internal/agent/{activity,prompt,response}.go`, corresponding `_test.go` files; reuse native schemas added in Task 7.

**Interfaces:**
- `agent.Harness` is the narrow consumer interface `Run(context.Context,harness.Request) (string,error)` for real/fake harness substitution.
- `agent.Activities{Harness agent.Harness, Workspaces *workspace.Manager, Artifacts *artifact.Store, Persona contracts.PersonaDescriptor}`.
- Separate typed methods `Implement`, `Review`, and `Report` take the corresponding concrete Task 2 messages. The YAML operation remains `agent.run`; the dispatcher selects a method from its literal result contract.
- `agent.BuildPrompt(input contracts.AgentContext, runtime contracts.InvocationContext) string` assembles the six labeled sections in the approved order; it performs no IO.

- [ ] **Write failing tests:** first implementation has empty feedback and optional issue URL; revision includes only the actual incoming rejection and same workspace; review receives exact candidate/check identity. Implementation requires a valid `commit_message`, and a completed receipt returns that exact message and checkpoint without another harness call. A report persona works without Git. Invalid review JSON or rejection without feedback errors. Saved completion receipt returns the old result without another harness invocation; failure before receipt reruns with fresh session and preserved edits.

  `TestAgentLostReplyUsesReceipt` and `TestRevisionFreshContext` must include:
  ```go
  require.Equal(t, 1, harnessCallsAfterRetry)
  require.Equal(t, previousCheckpoint.Digest, retried.Checkpoint.Digest)
  require.Contains(t, revisionPrompt, "current rejection")
  require.NotContains(t, revisionPrompt, "unselected old feedback")
  ```
- [ ] **Run:** `go test ./internal/agent -v`; expect missing activities.
- [ ] **Implement:** verify worker/persona revisions, acquire the matching workspace lease, check receipt, construct fresh prompt/session, invoke harness, validate schema, seal immutable checkpoint/report, atomically publish receipt, and return. Implementation output includes structured summary and proposed commit message; checkpoint publication is worker code. Review decision maps to named outcomes. Materialize review candidates from portable Git artifacts in the review checkout, preserving notes separately. Failed CI feedback includes its run/job links; never implicitly copy another persona's transcript or native home.
- [ ] **Verify:** tests pass with call-counting fakes and separate workspace roots. Assert candidate/check commit mismatch, cross-job artifact access, oversized results, and missing artifacts fail explicitly.
- [ ] **Commit:** `feat: execute persona steps with durable checkpoints and explicit feedback`.

## Task 9: Inspect Exact GitHub Actions Runs With gh

**Files:** Create `internal/githubci/{activity,client,result}.go`, JSON fixtures under `internal/githubci/testdata/`, and focused `_test.go` files.

**Interfaces:**
- `githubci.Activities{Client *githubci.Client}`; `Inspect(context.Context, contracts.CIInput) (contracts.CIResult,error)` returns `pending`, `passed`, or `failed`.
- `githubci.Commander` is `Output(ctx context.Context, args ...string) ([]byte,error)`; production implementation invokes `gh` directly with an environment supplied only to the CI worker. Tests substitute canned CLI JSON.
- `CIInput` includes candidate, workflow, event, and nonempty required job names; `CIResult` exports typed check report and feedback. It never owns a polling loop or checkout.

- [ ] **Write failing fixture tests:** another commit, branch, workflow, or event cannot pass; no matching run returns pending; newest matching run/latest attempt is selected deterministically; queued/in-progress returns pending; all required jobs plus workflow must succeed. Missing jobs, cancellation, auth failure, skipped conclusions, malformed JSON, pagination, unavailable logs, and transient/rate-limit failures follow the contract's classification.

  `TestCIExactCandidate` and `TestCIRequiredJobs` must include:
  ```go
  require.Equal(t, "pending", unrelatedGreenRun.Outcome)
  require.Equal(t, requestedCommit, passing.Checks.CandidateCommit)
  require.Equal(t, "passed", passing.Outcome)
  require.Error(t, completedRunMissingRequiredJobError)
  ```
- [ ] **Run:** `go test ./internal/githubci -v`; expect missing client/activity.
- [ ] **Implement:** use `gh run list`/`gh run view` JSON and `gh api --paginate` where needed for complete run/job enumeration. Set explicit repository/commit/workflow/event/branch arguments and inspect the selected attempt. Normalize typed JSON; publish bounded failed-job excerpts as artifacts when available. Return links and feedback even when logs are unavailable. Emit nonretryable operational errors for auth/missing required jobs/cancellation; transient transport failures remain retryable. Never dispatch/rerun CI or call an LLM.
- [ ] **Verify:** fixture tests pass without network, tokens, or a live repository; inspect fake argv to prove input text is not shell-expanded. Task 3's polling tests still pass using these result shapes.
- [ ] **Commit:** `feat: inspect GitHub CI with typed gh results`.

## Task 10: Expose Configured Jobs Through HTTP and A2A

**Files:** Modify `internal/contracts/{types,job}.go` additively; modify `internal/api/{jobs,http,a2a}.go`, `cmd/api/main.go`, `cmd/submit/{main,client}.go`; create focused `internal/api/*_test.go` files.

**Interfaces:**
- Extend submission `contracts.Job` with `Workflow string` and `Inputs map[string]string`, retaining existing legacy fields/struct JSON compatibility.
- `api.TemporalJobs` receives a `*definition.Catalog` and default workflow name at construction; keep `Jobs.Submit/Status/Cancel/Health` signatures stable for transport fakes.
- Preserve legacy `Result` decoding; add a separate optional `ExecutionResult` field to `JobStatus` for new runs. Determine workflow type from Temporal description before decoding its result/progress.
- API startup reads `WORKFLOW_DIR`, `WORKER_DESCRIPTOR_DIR`, `PERSONA_DIR`, `DEFAULT_WORKFLOW`, and `ARTIFACT_DIR`. The API does not read worker credential/native-home configuration.
- New generic CLI outcomes must not assume every successful workflow ends `approved`: retain exit 2 for `changes_requested`, exit 1 for execution failure, and exit 0 for other completed declared outcomes.

- [ ] **Write failing handler/client tests:** HTTP and A2A resolve equivalent inputs including Trollee URL; default branch works; legacy/new conflicting tasks fail; legacy round bounds cannot expand YAML limits; duplicate ID addresses first execution. A2A user text supplies absent task only when declared by the selected workflow. Unknown workflow and invalid definition/input return proper errors. Status decodes old and new completed histories; cancellation never falsely claims the external CI run was cancelled.

  `TestTransportInputParity` and `TestConflictingTaskFields` must include:
  ```go
  require.Equal(t, httpExecution.Inputs, a2aExecution.Inputs)
  require.Equal(t, "https://trollee.example/issues/123", httpExecution.Inputs["issue_url"])
  require.Equal(t, http.StatusBadRequest, conflictingTaskResponse.Code)
  ```
- [ ] **Run:** `go test ./internal/api ./cmd/submit -v`; expect configured submission/status assertions to fail.
- [ ] **Implement:** load/validate catalogs before readiness, snapshot at submission, start `FactoryWorkflowV1` with stable workflow IDs and no workflow retry policy. Do not impose the legacy fixed 3h execution limit on valid configurations with longer declared waits: expose deployment-owned `JOB_EXECUTION_TIMEOUT` (default 24h) and document it as an outer job deadline. Keep adapters thin. Serve trusted artifact IDs through artifact storage; retain the legacy patch path only for legacy results. Extend submit flags for workflow/repository/base branch/working branch/issue URL and new progress fields.
- [ ] **Verify:** tests pass with fake Temporal/job clients. Catalog restart tests show changed files affect new jobs only; a generic triage workflow is not given Git-specific validation or a manufactured `task` input.
- [ ] **Commit:** `feat: submit and report configured workflows over HTTP and A2A`.

## Task 11: Wire Workers and Verify the Complete Factory

**Files:** Create `cmd/worker/{main,config}.go`, public descriptors and instructions under `config/{workers,personas}/`, workflows under `config/workflows/`, and `tests/integration/` Go tests/fixtures. Modify `Dockerfile`, `compose.yaml`, `README.md`, and the documentation example link/location as needed; retain legacy worker binaries for history compatibility.

**Interfaces:**
- `cmd/worker` loads one public worker descriptor, workspace/artifact roots, and only the private native/credential configuration needed by that worker's advertised operations. It registers explicit versioned typed activities, not API/workflow handlers.
- Separate coder, reviewer, and GitHub worker deployments use this executable. Coder/reviewer have distinct workspace volumes. A separate artifact volume is available to authorized workers/API; orchestrator has neither workspaces nor credentials.
- New worker queues are `factory-v1-coder`, `factory-v1-reviewer`, and `factory-v1-github`, separate from legacy activity queues. The orchestrator registers both workflow types on its existing queue. Legacy worker services remain available as an explicit compatibility Compose profile so workers with incompatible activity registrations never race on the same queue.
- Add `software-change.yaml`, its patch-only compatibility example if retained, and `platform-triage.yaml`. Production examples are authoritative; documentation links to them rather than maintaining diverging copies.

- [ ] **Write failing integration scenarios:** the six-step workflow sees CI pending then failed, revises once with preserved workspace, passes CI/review, and ends approved. An independent triage job reuses a persona while declaring different inputs. Restart a worker and reopen its job files. Inject a push failure and verify agent call count does not increase. Verify both HTTP and A2A against persisted Temporal history.

  `TestFactoryMockRecovery` must include:
  ```go
  require.Equal(t, "approved", result.Outcome)
  require.Equal(t, 2, implementationVisits)
  require.Equal(t, originalWorkspace, workspaceAfterRestart)
  require.Equal(t, resultCommit, bareRemoteCommit)
  ```
- [ ] **Run:** `go test ./... ./demo/...` and the opt-in integration command `FACTORY_INTEGRATION=1 go test ./tests/integration -v`; record baseline failures before wiring. Do not make ordinary unit tests depend on Docker or network.
- [ ] **Implement:** install `gh` in the worker image; configure generic workers with explicit registration lists and no service-role switches. Preserve intentional gateway settings. Keep credential-free mock mode using a local bare Git fixture and a deterministic fake `gh` executable that emits the same CLI JSON fixtures; it does not call GitHub or invoke local test checks as production CI behavior. For mock Git transport, retain canonical submitted HTTPS URLs and apply a container-local Git URL rewrite to the fixture remote; do not weaken production submission validation to accept arbitrary local paths. Native mocked harnesses implement typed implementation/review/report responses. Mount configs as ordinary files and document ConfigMaps as deployment delivery only.
- [ ] **Verify:** `gofmt` changed Go files; `go test ./... ./demo/...`; `go test -race ./internal/...`; `go vet ./...`; `docker compose config --quiet`; build images and run the opt-in mock integration scenario. Use the container runtime to kill a worker with an active child, confirm no child survives, then restart and verify safe workspace acquisition. No live push, model call, cluster, or secret-store access is needed.
- [ ] **Verify replay:** integration tests fetch completed new and legacy execution histories and replay them with registered workflow functions; require no nondeterminism errors. Preserve any incompatible legacy harness behavior through adapters, not workflow edits.
- [ ] **Review maintainability:** check imports follow the dependency map, non-agent worker startup does not demand a model key, no service dispatcher exists, prompts stay out of Git/CI code, and retry/receipt/process logic has one clear owner. Remove helpers that only hide a single SDK call. Check new file sizes for mixed responsibilities rather than imposing an arbitrary line count.
- [ ] **Commit:** `feat: wire configurable workers and verify factory execution`.

## Self-Review and Handoff

Coverage: Tasks 1–2 cover the YAML/submission/descriptor contract; Task 3 covers
serial execution, bounded loops, status, and timers; Tasks 4–8 cover durable
outputs, workspace/session isolation, mechanical Git operations, and agent
handoffs; Task 9 covers GitHub CI through `gh`; Task 10 covers ingress and old/new
execution compatibility; Task 11 covers deployment-neutral wiring, examples,
mock end-to-end recovery, replay, and code-quality review.

The only `any`/raw JSON boundaries in this plan are configuration/binding,
Temporal SDK dispatch, and receipt serialization. Activity implementations use
concrete types. New activity behavior can be reviewed independently of the
interpreter. Planning has not modified product code or started implementation.

Before execution: review this plan and select native execution or task-by-task
subagents. Then invoke the selected execution skill and the worktree skill;
check existing workspace state before creating isolation or moving documents.
Do not repeat the previously interrupted documentation-commit approval request
without new user authorization. Documents are currently uncommitted; preserve
them when establishing the implementation workspace.
