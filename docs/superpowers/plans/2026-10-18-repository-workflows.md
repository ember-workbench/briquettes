# Repository-owned Workflows Implementation Plan

> **For agentic workers:** Use superpowers:executing-plans for native execution, or superpowers:subagent-driven-development if the user selects delegation. Track steps with checkboxes. Do not commit documents before the user reviews them; do not start implementation before plan review.

**Goal:** Load a target repository's named workflow from its requested base branch, independently of worker startup, using the `.midnight/` convention.

**Architecture:** Deployment-owned worker descriptors drive handler registration and submission validation. A Git loader supplies one definition and its source commit; shared submission preparation validates explicit inputs and freezes routing, source, and request context. Existing typed activities and serial execution remain.

**Tech Stack:** Go, Git subprocesses, YAML, Temporal, Docker Compose.

**Spec:** [Repository-owned workflows](../specs/2026-10-18-repository-workflows-design.md).

## Global Constraints

- Required top-level locators: `repository`, `base_branch`, `workflow`.
- Workflow path: `.midnight/workflows/<name>.yaml`; instruction root: `.midnight/instructions/`.
- Keep `inputs.task` as a workflow-declared string with explicit operation bindings.
- Reject undeclared inputs; do not add spec-file inputs or malicious-prompt handling.
- Reuse gateway Git rewrites; no Git token or `GH_TOKEN` in the API.
- Workflow loading has a 30-second timeout and the existing 256 KiB YAML limit.
- Preserve the 64 KiB instruction limit, workspace ownership, receipts, typed results, and retry behavior.
- No live discovery, new version negotiation, homelab ConfigMaps, publishing, or external rollout.
- Worker defaults ship in the image under `config/workers/`, selected with `WORKER_DIR`.
- Use named constants for shared domain/protocol values, paths, and operational limits, per `AGENTS.md`.
- All work stays local. Leave this plan and the spec edits uncommitted for review.

## Review Focus

- Branch names containing `/` must select that branch; names resembling Git options must fail before subprocess invocation. Test in Task 3.
- A2A text must not silently satisfy a missing declared `task`; HTTP and A2A must validate the same explicit input map. Test in Task 4.
- A valid repeated job ID must keep its first accepted snapshot when the branch subsequently changes. Test in Task 4.
- Submission clients must allow the 30-second loading budget rather than retain their current 15-second HTTP timeout. Test in Task 4.
- The mock API must wait for the seeded remote and use its local rewrite; tests must never fall through to the real gateway. Verify in Task 5.

---

## File and interface boundaries

- `internal/definition/workers.go`: independent worker descriptor loading and checks.
- `internal/definition/resolve.go`, `bindings.go`: validate/resolve a supplied definition against workers and request context; no Git or Temporal access.
- `internal/repositoryworkflow/load.go`, `git.go`: source retrieval, bounded subprocesses, and temporary repository cleanup; no worker setup or Temporal access.
- `internal/api/submission.go`: locator validation, loader invocation, resolution, and Temporal acceptance shared by HTTP/A2A.
- `internal/contracts/{job,definition,execution}.go`: request fields, frozen source context, and existing activity wire types.
- `cmd/worker/config.go`: worker composition independent of workflows.
- `internal/agent/instruction_files.go`, `prompt.go`: instruction root and prompt labels only.

### Task 1: Configure workers independently

**Files:** Create `internal/definition/workers.go`, `workers_test.go`, and `config/workers/{coder,reviewer,github}.yaml`. Modify `cmd/worker/config.go`, `config_test.go`; retain `cmd/worker/register.go`.

**Interfaces:** Produce `definition.LoadWorkers(dir string) (map[string]contracts.WorkerDescriptor, error)`. YAML files omit ID; their basename supplies `WorkerDescriptor.ID`. Reuse the descriptor's queue, revision, workspace owner, and operations fields.

- [x] Add `TestLoadWorkersIndependentOfWorkflows`: load worker descriptors with no workflow directory present and assert coder routing/owner/operations match the defaults. Add invalid-descriptor cases for unknown operations, duplicate queues/IDs, empty queue/revision, invalid owners, and workspace operations without an owner. Reject an empty worker catalog.
- [x] Add `TestWorkerStartsWithoutWorkflowCatalog` and handler-registration coverage: setting `WORKER_DIR` and `WORKER_ID` is sufficient, an unknown ID fails, and `agent.run` exposes all three typed modes. GitHub-only startup must not require model settings.
- [x] Run `go test ./internal/definition ./cmd/worker`; confirm the new behavior fails before implementing it.
- [x] Implement the loader with the existing strict decoding and confined file-reading helpers. Use this loader in worker startup; remove its `WORKFLOW_DIR` dependency. Keep identity/revision guards and dependency construction unchanged.
- [x] Supply coder/reviewer descriptors with their Git and agent operations, and GitHub with PR/CI operations; preserve existing queues, revision `1`, and owners. These are supported capabilities, not a union derived from workflows.
- [x] Run `go test ./internal/definition ./cmd/worker`; expect PASS.

### Task 2: Resolve explicit requests and generic workflow inputs

**Files:** Modify `internal/contracts/{job,definition,execution}.go`, `internal/definition/{catalog,resolve,bindings,freeze}.go`, their tests, `internal/operations/bindings.go`, `internal/orchestrator/workflow.go`, and `config/workflows/{software-change,platform-triage}.yaml`. Add `internal/operations/bindings_test.go`.

**Interfaces:**

- Add `Repository` and `BaseBranch` string fields to `contracts.Job`, alongside `Workflow` and `Inputs`; JSON names match the approved request.
- Add `contracts.RequestContext{Repository, BaseBranch, Workflow string}` and `contracts.WorkflowSource{Repository, BaseBranch, Commit, Path string}` with snake-case JSON fields.
- Add `Request contracts.RequestContext` and `Source contracts.WorkflowSource` to `contracts.Execution`; add `Request contracts.RequestContext` to `contracts.BindingState`.
- Produce `definition.ValidateLocator(job contracts.Job) error` and `definition.Resolve(job contracts.Job, d contracts.Definition, source contracts.WorkflowSource, workers map[string]contracts.WorkerDescriptor) (contracts.Execution, error)`.
- Retain `definition.Freeze`, `operations.ResolveBinding`, and `operations.BuildInput` signatures. Remove startup workflow catalog discovery when Task 4 removes its last runtime caller.

- [x] Add `TestResolveSuppliedDefinition`: require locators, check workflow-name match, resolve declared defaults and only used workers, and assert source/request metadata participates in a detached frozen snapshot.
- [x] Add `TestInputValidationUsesDeclarations`: a workflow may require `task` or another string name; missing required values, undeclared inputs, oversized values, and invalid declared types fail. An arbitrary name explicitly bound to an agent's `task` works; `task` receives no implicit treatment.
- [x] Add `TestRequestBindings`: all three `request.*` references resolve to validated strings, unknown request references fail, and request values are not inserted into `Inputs`. Preserve existing `inputs`, `steps`, and `incoming` references and type/availability checks.
- [x] Run `go test ./internal/definition ./internal/operations ./internal/orchestrator`; confirm the new tests fail.
- [x] Implement supplied-definition resolution against Task 1 workers. Remove workflow-authored worker declarations from new templates and schema; retain frozen execution worker descriptors and invocation guards. Keep existing graph, ownership, operation, and checkout checks.
- [x] Update interpreter state to carry frozen request context. Replace checkout/PR template bindings from `inputs.repository`/`inputs.base_branch` with `request.repository`/`request.base_branch`; remove those input declarations. Leave `inputs.task` and its bindings unchanged.
- [x] Adapt existing definition/interpreter test helpers to parse templates and pass descriptors explicitly. Preserve historical replay behavior where already covered; do not add a new compatibility subsystem.
- [x] Run the targeted packages again; expect PASS. Temporary old submission callers are migrated in Task 4 before the full suite.

### Task 3: Fetch the named workflow through Git

**Files:** Create `internal/repositoryworkflow/{load,git,load_test}.go`. Reuse `internal/process/run.go` for subprocess cancellation and `internal/definition/load.go` for strict YAML parsing.

**Interfaces:** Produce `repositoryworkflow.Loaded{Definition contracts.Definition, Source contracts.WorkflowSource}` and `(*repositoryworkflow.Loader).Load(ctx context.Context, repository, baseBranch, name string) (Loaded, error)`. `Loader` accepts a temporary-parent directory for tests; production defaults to the OS temporary directory. Define `repositoryworkflow.ErrInvalidSource` for missing branch/file, invalid locators, unsupported file types, and invalid YAML/name.

- [x] Add `TestLoadRequestedBranchAndName` using a local bare Git fixture reached via a canonical HTTPS URL and Git `insteadOf` environment configuration. Give `main` and `feature/custom-flow` different YAML; assert content, full commit SHA, and exact conventional path match the request.
- [x] Add cases for invalid branch/workflow names, missing branch/file, YAML name mismatch, invalid/oversized YAML, symlink/submodule entries, and gateway/subprocess failure. Require input/source failures to match `ErrInvalidSource`; infrastructure failures must not match it.
- [x] Add `TestLoadCancellationAndCleanup` with a controlled test Git executable, plus success/failure cleanup assertions. Confirm no agent instructions or working checkout are created. A failure fixture must not contact a live host.
- [x] Run `go test ./internal/repositoryworkflow`; expect the new tests to fail before implementation.
- [x] Implement shallow fetch of the exact branch into a temporary bare repo using argument-based Git commands. Respect inherited transport rewrites and `GIT_TERMINAL_PROMPT=0`; disable hooks. Apply `context.WithTimeout(ctx, 30*time.Second)` across loading.
- [x] Resolve the fetched commit once. Inspect the tree entry and reject modes other than regular file modes; enforce the 256 KiB limit before reading the blob. Parse its bytes, check the requested name, populate source metadata, and always remove temporary files. Preserve cancellation and avoid classifying authentication/network failures as missing files.
- [x] Run `go test ./internal/repositoryworkflow`; expect PASS.

### Task 4: Wire HTTP, A2A, and CLI to repository loading

**Files:** Modify `internal/api/{jobs,submission,a2a}.go`, `jobs_test.go`, `cmd/api/main.go`, `cmd/submit/{main,client,client_test}.go`. Add `cmd/submit/request.go`, `request_test.go` for a small testable CLI request builder if needed.

**Interfaces:** Add an API-local `WorkflowLoader` interface with Task 3's `Load` signature. Replace `TemporalJobs.Catalog` and `DefaultWorkflow` with `Loader WorkflowLoader` and `Workers map[string]contracts.WorkerDescriptor`. Change preparation to `prepareSubmission(ctx context.Context, job contracts.Job) (contracts.Execution, error)`.

- [x] Add `TestSubmitLoadsAndFreezesRepositoryWorkflow` with a recording loader and Temporal client: assert all three locator values are forwarded, declared inputs resolve, and Temporal receives the frozen source and worker snapshot. A later definition change must not mutate the accepted execution.
- [x] Add `TestSubmitRejectsBeforeExecution`: malformed locators never invoke the loader; missing files and invalid definitions never call Temporal; infrastructure failures remain service errors. HTTP maps invalid submission errors to 400 and service failures to 500; A2A uses corresponding existing error translation.
- [x] Add HTTP/A2A parity cases for missing locators, unknown inputs, and a required `task` missing from metadata despite message text being present. Remove `Job.MessageText` and automatic text-to-task behavior; the CLI supplies explicit inputs for both transports.
- [x] Add a repeated-job test with changed loader contents: a valid duplicate returns the original job identity and does not replace the first execution's snapshot. Preserve the existing Temporal duplicate policy.
- [x] Add CLI tests for top-level locator serialization in HTTP/A2A metadata and required locator flags. Keep positional task text in `inputs.task`, plus existing working-branch and issue inputs. Increase the client HTTP timeout to 45 seconds; assert it exceeds the 30-second fetch budget.
- [x] Run `go test ./internal/api ./cmd/submit`; confirm the new assertions fail.
- [x] Implement shared preparation in order: validate/generate job ID, validate locators, load source, resolve with workers, start Temporal. Wrap only invalid submission/source errors with `contracts.ErrInvalidJob`; retain cancellation and infrastructure errors.
- [x] Wire `cmd/api` to Task 1's worker loader and Task 3's repository loader; remove `WORKFLOW_DIR`/`DEFAULT_WORKFLOW` startup requirements. Update strict A2A metadata decoding and CLI request construction. Remove unused catalog runtime APIs after migrating remaining callers.
- [x] Run `go test ./internal/api ./cmd/submit ./internal/definition ./cmd/api`; expect PASS.

### Task 5: Migrate instructions, deployment defaults, and end-to-end fixtures

**Files:** Modify `internal/agent/{instruction_files,prompt}.go` and their tests, `internal/contracts/instruction_files.go`, `tests/integration/{seed.sh,factory_test.go}`, `compose.yaml`, `compose.mock.yaml`, `tests/ci/compose.yaml`, `Dockerfile`, `README.md`, `docs/how-it-works.md`, and `docs/superpowers/specs/2026-10-17-workflow-contract.md`. Move fixture instruction files from `tests/fixtures/slug-project/.workflow/` to `.midnight/instructions/`; add workflow fixtures through seeding.

**Interfaces:** Instruction names remain relative strings such as `IMPLEMENT.md`. Deployment exposes `WORKER_DIR`; the API inherits the same Git rewrite as coder/reviewer. No new credentials or external deployment interfaces.

- [x] Update instruction tests to require `.midnight/instructions/`, preserve ordered contents and 64 KiB/UTF-8 checks, reject traversal and symlink escapes, and assert old `.workflow/` files alone do not satisfy a configured instruction. Update prompt path-label assertions.
- [x] Run `go test ./internal/agent ./internal/contracts ./internal/operations`; confirm path expectations fail before updating loading and labels. Then change the root, move fixture files, and rerun; expect PASS.
- [x] Update mock seeding to copy example YAML into `.midnight/workflows/` before the initial fixture commit. Use fresh isolated test volumes. Supply repo/base/name plus explicit `inputs.task` in both integration transports, including triage.
- [x] Give the production API the current gateway rewrite. Give both mock APIs only the fixture rewrite, a read-only seeded Git volume, and seed completion dependency. Replace `WORKFLOW_DIR` with image-bundled worker defaults in all stacks; preserve workspace/artifact volumes. Keep homelab ConfigMaps absent and `GH_TOKEN` confined to the GitHub worker.
- [x] Update docs/examples for the request shape, explicit inputs and `request.*` bindings, worker defaults, new paths, and required triage locators. Update Dockerfile comments/copies only where needed; do not change historical design narratives.
- [x] Run `go test ./...`, `go test -race ./internal/...`, and `go vet ./...`; expect PASS. Run `docker compose config --quiet` and mock override validation with project-local settings; expect exit 0.
- [x] Run `TEST_NAMESPACE=repo-workflows scripts/ci-integration.sh`; expect isolated recovery, revision, exact-candidate, A2A triage, and Temporal replay checks to pass. Report any unavailable Docker/runtime dependency explicitly; do not claim an unrun check passed.
- [x] Review the complete diff against this spec, verify `git diff --check`, and report changed behavior, checks, and limitations. Do not publish, change homelab, or create commits without following the user's review instruction.

## Handoff

The tasks share request/worker types and run naturally in sequence. Native
execution is the recommended approach: implement in this session, then review
the complete change. Delegated execution is available if the user prefers it.
Wait for plan review and execution-method selection before starting product code.
