# Deployment Revisions Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Mount homelab-owned configuration, create retry-safe PRs through explicit workflow steps, and inspect exact-candidate CI without repository-specific workflow parameters.

**Architecture:** Keep the serial interpreter and fixed typed operation registry. Implement PR reconciliation and commit CI as non-agent activities on the GitHub worker; homelab selects their placement and supplies read-only configuration. Demo CI runs on PR changes and main pushes.

**Tech Stack:** Existing Go 1.26, Temporal Go SDK, gh CLI, YAML, Kustomize, GitHub Actions; no additional runtime dependencies.

**Spec:** [Approved deployment revisions design](../specs/2026-10-17-deployment-revisions-design.md)

**Execution record:** [Local verification and review results](../verification/2026-10-17-deployment-revisions.md). The original task checklists below are retained as the approved plan; the execution record lists the deferred minor test improvement.

## Global Constraints

- Execute graph steps serially; retain routing, activity retries, polling, and bounded loops. Retain implementation, review, and report result contracts.
- Kubernetes and Temporal namespaces remain `briquettes`.
- Use the existing Temporal server, agent gateway, and Git proxy.
- Preserve separate permissions, credentials, tools, and persistent workspaces per persona, with one PVC per persona using `synology-iscsi-ephemeral`.
- Use a fresh noninteractive agent session per invocation and Codex YOLO mode.
- Coding succeeds only after its activity commits and verifies a clean worktree. Pushing remains a separate activity.
- Exchange candidates through GitHub push/fetch, without archives, Git bundles, or a shared workspace PVC.
- Add no network policies. Claude and arbitrary agent decision outcomes remain deferred. Worker restart/recovery testing remains deferred.
- No cluster access, secret-value retrieval, merge, deployment, or live smoke run is authorized by these revisions.
- No required-check discovery, policy file, GitHub settings change, image-tag update, or automatic PR creation against a real repository during verification.
- Homelab documentation links to source configuration rather than duplicating tags, endpoints, or model settings.
- Continue application branch `feat/configurable-factory`. Before editing homelab, fetch origin, update clean main by fast-forward, and create `feat/briquettes-config-mounts`. Create demo branch `ci/pr-and-main` from refreshed main. Reinspect instructions and worktrees first; never discard concurrent changes.
- Use Conventional Commits. Keep work local and unmerged; pushing/opening revision PRs is a separate publishing decision because that triggers CI.

## Review Focus

- A newer candidate moves the branch during PR reconciliation: reject a mismatched head rather than claim the wrong candidate (Task 1).
- A rerun retains older failed data: latest execution wins within an identity, while distinct apps remain distinct (Task 2).
- Diagnostics contain large or escaped Unicode text: bound the final encoded activity result below 64 KiB, not just individual excerpts (Task 2).
- ConfigMap hashes change beneath worker suffix overlays: every rendered mount references an existing generated ConfigMap and rolls its owning consumer (Task 4).
- Historical CI definitions contain old inputs: replay their existing activity calls without allowing those inputs in newly submitted configuration (Task 3).

## Task 1: Retry-safe PR activity

**Files:** Create `internal/contracts/pr.go`, `internal/githubpr/activity.go`, `internal/githubpr/activity_test.go`; modify `internal/contracts/temporal.go`.

**Interfaces:**
- `contracts.PRInput { Invocation; Candidate CandidateRef; BaseBranch, Title, Body string }` with JSON fields `candidate`, `base_branch`, `title`, `body`.
- `contracts.PRResult { Outcome, URL string }` with fields `outcome`, `url`.
- Constant `CreateGitHubPRActivity = "CreateGitHubPRV1"`.
- `githubpr.Commander` exposes `Output(context.Context, ...string) ([]byte, error)`.
- `githubpr.Activities { Command Commander }` exposes `Create(context.Context, contracts.PRInput) (contracts.PRResult, error)`.

- [ ] Write table-driven fake-command tests in `TestCreateReconcilesPR`. Assert these cases: no PR creates once and returns its URL; existing matching open PR creates zero times; create succeeds remotely but returns an error then reconciliation returns the existing URL; duplicate-create conflict reconciles the other creator's PR; a repeated invocation returns the same URL with no second POST.
- [ ] Add `TestCreateRejectsMismatch`: wrong head SHA, repository, base, head branch, closed/merged match, multiple matches, and branch movement after POST each return an error and never return `completed`. Include 401/403, cancellation, and 429 classification. Test literal metacharacters in title/body reach argv without shell evaluation.
- [ ] Run `go test ./internal/githubpr -v`; expect missing package/types before implementation.
- [ ] Implement the interfaces. Validate GitHub HTTPS repository, exact hexadecimal commit, nonempty valid branches, and nonblank title. Derive the title from its first nonblank line and cap it at 256 runes so multiline task text is usable. Use gh argv, never a shell. Fetch the branch and paginate PRs with `state=all`, head owner/branch, and base filters; verify response identities rather than trusting filters alone. POST explicit head/base/title/body only after no match; reread after uncertain errors and verify remote branch plus PR head before returning. Authentication/configuration errors are nonretryable; rate limits and transport errors retry. Preserve context cancellation.
- [ ] Run `go test ./internal/githubpr ./internal/contracts -v`; require all new cases pass.
- [ ] Commit `feat(github): add retry-safe PR creation activity` with only Task 1 files.

## Task 2: Exact-commit CI activity

**Files:** Create `internal/githubci/commit.go`, `internal/githubci/checks.go`, `internal/githubci/diagnostics.go`, `internal/githubci/commit_test.go`, and recorded response fixtures under `internal/githubci/testdata/`; modify `internal/contracts/ci.go`, `internal/contracts/temporal.go`. Keep legacy `activity.go`, `result.go`, and existing tests for their recorded contract.

**Interfaces:**
- `contracts.CommitCIInput { Invocation; Candidate CandidateRef }`.
- Constant `InspectGitHubCommitCIActivity = "InspectGitHubCIV2"`.
- `githubci.Activities.InspectCommit(context.Context, contracts.CommitCIInput) (contracts.CIResult, error)`.
- Add `CICheck` with `name`, `source`, `app_id,omitempty`, `status`, `conclusion`, and `url`; add `Results []CICheck` as `results,omitempty` in `CICheckReport`. Existing legacy fields remain decodable; new reports leave workflow-specific fields empty and make `workflow` omittable.

- [ ] Write `TestCommitCIOutcomes` using the new command fixture. Exact assertions:

```text
no checks/statuses -> pending
successful suite without checks/statuses -> pending
one successful check -> passed
one successful commit status -> passed
successful check plus queued suite -> pending
failed check plus pending check -> failed with nonempty feedback
completed skipped/neutral/cancelled/timed_out/action_required -> failed
status error/failure -> failed; status pending -> pending
wrong returned SHA or unknown state -> error, never passed
```

- [ ] Add `TestCommitCILatestAndPagination`: newer successful execution supersedes an older failure for the same suite/app/name; newer pending supersedes older success; a different app's same-name failure still fails; latest status per context wins; a failure on page two fails. A discovered unfinished suite with no job yet stays pending. Terminal unsuccessful suites prevent passing; a rerun updates its suite rather than retaining stale conclusions.
- [ ] Add `TestCommitCIFeedback`: failed check output and annotations include names/URLs and actionable text; Actions logs are selected from the associated run/attempt after verifying its head SHA; log fetch failure does not hide failure; cancellation propagates; large ASCII, Unicode, and escaped strings satisfy `len(json.Marshal(result)) < 64*1024`. Test 401/403 are nonretryable and 429 remains retryable.
- [ ] Run `go test ./internal/githubci -run 'TestCommitCI' -v`; expect undefined new interfaces.
- [ ] Implement commit inspection with existing `Client.read` and CLI. Read paginated `/commits/{sha}/check-runs?filter=all`, `/commits/{sha}/check-suites`, and `/commits/{sha}/status`, using the literal SHA. Validate check/suite `head_sha` and status response `sha`. Select latest check by app ID, suite ID, and name using start time then ID; latest status by context/time/ID. A distinct suite is retained because it can represent another workflow. Normalize queued/in-progress/waiting/requested/pending states to pending, completed success to pass, and documented unsuccessful terminal states to failure; unknown states error. Aggregate with failure before pending before pass, and require a nonempty check/status set.
- [ ] Implement bounded diagnostics: include failing check output/annotations, status descriptions, links, and associated Actions failed-log excerpts when available. For Actions logs discover runs by head SHA and check-suite identity, verify run attempt, and fetch only failed logs. Limit excerpts to 8 KiB each, feedback to 12 KiB, and the encoded result to 60 KiB, trimming diagnostic text and extra displayed items with an explicit truncation note. Compute outcome over every item before trimming. Never turn optional diagnostic fetch errors into success.
- [ ] Run `go test ./internal/githubci ./internal/contracts -v`; require new and legacy tests pass.
- [ ] Commit `feat(ci): inspect reported checks for exact candidate commits`.

## Task 3: Operation contracts, graph, and mock integration

**Files:** Modify `internal/operations/{contracts,bindings}.go`; create `internal/operations/github_test.go` and `internal/orchestrator/testdata/legacy-software-change.yaml`; modify `internal/definition/{load_test,resolve_test}.go`, `cmd/worker/{config,register,config_test}.go`, `internal/orchestrator/workflow_test.go`, `config/workers/github.yaml`, `config/workflows/software-change.yaml`, `tests/integration/gh`, `tests/integration/factory_test.go`, `README.md`, and `docs/superpowers/specs/2026-10-17-workflow-contract.md`.

**Interfaces:** `github.pr.create` accepts the Task 1 fields and exports `url` with `completed`; new `github.ci.inspect` accepts only `candidate`, exports existing `checks` and `feedback`, and schedules `InspectGitHubCIV2` with `CommitCIInput`.

- [ ] Write contract tests asserting `Describe`/`BuildInput`/`DecodeResult` use the exact typed inputs, activities, exports, and outcomes above. Missing PR fields, undeclared outputs, and legacy CI parameters in a newly loaded catalog must fail. Extend the non-agent-worker test to PR-only and PR+CI descriptors; both must load with no harness or workspace.
- [ ] Save the original five-step workflow as `testdata/legacy-software-change.yaml` before editing the example. Add `TestFrozenLegacyCISchedulesV1`: execute that frozen definition directly in the Temporal test environment with only the V1 CI activity registered; assert the original five-step order and original CI input values. This pins the historical scheduling decision without accepting legacy parameters for new submissions.
- [ ] Write serial graph expectations `prepare, implement, push, pr, checks, review`; verify a PR transport retry does not rerun implementation or push, CI failure returns fresh feedback to implementation, revision candidates revisit the same PR step, and the terminal history exports the PR URL. Add a graph with PR after an existing report stage to demonstrate configuration-controlled placement. Locate polling steps by ID, replacing fragile numeric indices. Preserve bounded visits, polling timeout/cancellation, and clean-commit/session tests.
- [ ] Run `go test ./internal/operations ./internal/definition ./internal/orchestrator ./cmd/worker -v`; require failures correspond to the new operation/input expectations.
- [ ] Wire PR and V2 CI through the existing registries. Instantiate `githubpr.Activities` with `githubci.CLI`; keep its small structural Commander interface and avoid unrelated CLI refactoring. Register both V1 and V2 CI names under the GitHub capability for historical tasks. For a frozen legacy definition containing its three old CI fields, `Describe`/`BuildInput` retain V1 decoding; catalog `ValidateStep` rejects those inputs for new submissions. Replay consumes frozen definitions directly. Do not add activity-specific branches to the orchestrator.
- [ ] Update the example graph: push routes to `pull-request`, that step uses `github.pr.create`, routes to checks, binds candidate/base/task/implementation summary, and allows three visits. Checks bind candidate only and retain existing polling/revision routes. Enable both operations on the GitHub worker. Keep triage unchanged. Update tests that count steps/history.
- [ ] Update the deterministic gh fixture to emulate branch/PR reconciliation and commit checks/suites/statuses, including initial pending and failing/passing revisions. Store mock PR identity in `/mock-state`; infer current head from fixture Git. Assert one PR identity and candidate-correct CI results in the integration test; maintain its local replay assertions. Do not call real GitHub.
- [ ] Update user documentation and the current contract document for PR URL exports, simplified CI, and its inability to detect unreported expected checks. Preserve historical design documents with a link to the superseding spec rather than rewriting historical claims.
- [ ] Run `go test ./... -timeout 90s`; require PASS. Verify replay selects recorded V1 activity for legacy history and V2 for the revised graph.
- [ ] Commit `feat(workflow): configure PR handoff before commit checks`.

## Task 4: Homelab owns the mounted catalog

**Files (homelab):** Create `apps/base/briquettes/config/{workflows/software-change.yaml,workers/coder.yaml,workers/reviewer.yaml,workers/github.yaml,personas/coder.yaml,personas/coder.md,personas/reviewer.yaml,personas/reviewer.md}`. Modify `apps/base/briquettes/{kustomization.yaml,README.md,api/deployment.yaml,worker/resources.yaml,workers/coder/kustomization.yaml,workers/reviewer/kustomization.yaml,github/deployment.yaml}`.

**Interfaces:** Keep `/config/workflows`, `/config/workers`, `/config/personas`, and current environment paths. Generate ConfigMaps `workflow-catalog`, `worker-descriptors`, `persona-coder`, and `persona-reviewer` from homelab files, using default hash suffixes. API projects all catalog files into those three subdirectories; each persona projects only its own descriptor/instructions; GitHub mounts only its descriptor.

- [ ] Refresh/branch homelab following Global Constraints and its AGENTS.md. Render a baseline with `kustomize build apps/base/briquettes` to a temporary file; this is local rendering only.
- [ ] Define expected render assertions: namespace `briquettes`; two private PVCs with `synology-iscsi-ephemeral`; no catalog-copy init containers or catalog emptyDir; workspace initializer remains; config mounts read-only; every projected ConfigMap reference resolves; no GitHub token reference on API/coder/reviewer; existing native config mounts and Git proxy environment preserved. The current baseline must fail the new mount assertions.
- [ ] Add homelab-owned copies of the revised software-change graph and public descriptors/instructions. Generate root ConfigMaps with explicit keys. Mount a projected `catalog` volume at `/config` for API/personas using per-key paths `workers/...`, `personas/...`, `workflows/...`; keep each directory and its instruction file inside the same projected-volume root for symlink-safe loading. Use persona overlay patches to choose only that persona's sources. Replace GitHub descriptor emptyDir with its generated ConfigMap. Remove only copy init containers.
- [ ] Update homelab README ownership and required GitHub permissions: Actions/checks/statuses read, contents read for branch identity, pull requests read/write for publishing. Describe credential provisioning without accessing tokens. Leave image tags and endpoints authoritative in their existing source files and unchanged.
- [ ] Render again. Inspect the assertions above and compare resource counts, storage, credentials, and image resolution against baseline. In a temporary copy of the briquettes source tree (outside committed files), extract the rendered catalog into `config/`, then run `go test ./internal/definition -run TestDeploymentCatalog -v` adjusted in that temporary test to expect only the deployed `software-change` name. Use the existing projected-file test unchanged. Confirm a filename differing from declared workflow name resolves by the declared name.
- [ ] Change one input configuration in a temporary copy and render again; assert the generated hash and affected pod references change. No remote validation or connected Kubernetes command is permitted.
- [ ] Commit in homelab: `feat(briquettes): mount deployment-owned configuration`.

## Task 5: Demo PR and main CI triggers

**Files (demo):** `.github/workflows/ci.yml` only.

**Interface:** PR types `[opened, synchronize, reopened]`; `push.branches: [main]`; checkout `ref: ${{ github.event.pull_request.head.sha || github.sha }}`. Existing job and briquettes stay unchanged.

- [ ] Refresh demo main and create the conventional branch from Global Constraints, after confirming no concurrent edits.
- [ ] Apply the trigger filter and checkout ref. Inspect the diff and parse YAML locally using an existing YAML parser; assert exactly those events/PR types/main branch and checkout expression. Run `go run main.go` to confirm the demo still executes. No new permanent test suite is needed for this small YAML edit.
- [ ] Commit `ci: run candidate checks on PR changes and main pushes`. Do not push the branch or trigger a run.

## Task 6: Final local verification and review

**Files:** Create `docs/superpowers/verification/2026-10-17-deployment-revisions.md` in briquettes with actual results and explicit unavailable checks.

- [ ] Run `gofmt -l cmd internal tests/integration`; require empty output. Run `go test ./... -timeout 90s`, `go test -race ./internal/... -timeout 90s`, and `go vet ./...`; require successful exits.
- [ ] Check Docker's selected context before integration. If it points to a local daemon, run `TEST_NAMESPACE=deployment-revisions-20261017 scripts/ci-integration.sh`; this creates only an isolated mock stack and cleans its own resources. If remote/unknown/unavailable, record the limitation; do not connect to a remote daemon or cluster to substitute verification. Do not add or run worker restart experiments beyond existing local mock CI coverage.
- [ ] Re-run the local homelab render only after changes from review; check demo YAML and `git diff --check` in all three repositories. Record the preserved image tag as unchanged by linking its authoritative manifest, without duplicating it in README.
- [ ] Review against every spec section: scope, PR retry safety, exact SHA, pending behavior, graph placement, permissions, mounts, namespace/storage/session invariants, and historical replay. Address discovered defects with focused tests and Conventional Commits.
- [ ] Commit the verification record as `docs: record deployment revision verification`. Report application/homelab/demo branches and commit IDs, test results, and any limitations. Leave everything unmerged, undeployed, and without another live smoke test.

## Plan review

The six tasks cover all spec sections. PR and CI tests pin the five review-focus
conditions; mount validation covers the deployment boundary; demo checks verify
its restricted trigger change. Integration remains a local mock check. No new
persona, routing outcome, workflow language feature, or infrastructure service is
introduced. Implementation begins after plan review and execution-method selection.
