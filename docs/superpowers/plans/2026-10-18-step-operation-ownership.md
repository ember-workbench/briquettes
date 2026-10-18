# Configurable Step and Operation Ownership Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** Make configured steps, operation contracts, activity execution, and Git recovery understandable through clear ownership.

**Architecture:** Keep the existing packages and public workflow vocabulary. Operations declare supported behavior, definition validates configured steps, and the orchestrator schedules activities. Git activities adapt a concrete Git implementation; checkout metadata and private copying stay together in gitops. CI has one exact-commit implementation named V1.

**Tech Stack:** Go 1.26, Temporal Go SDK, Git CLI, GitHub CLI, existing Go and Compose integration tests.

**Spec:** [Configurable steps and operation ownership](../specs/2026-10-18-step-operation-ownership-design.md), including the user's subsequent single-CI and utility-ownership instructions.

## Global Constraints

- Use the existing packages; remove `internal/filetree` after moving its sole caller's implementation into gitops.
- Preserve workflow YAML, activity scheduling order and IDs, phase identities, workspace addresses, and Git durable record formats.
- CI is the explicit exception: one `CIInput`, one `Activities.Inspect`, one `InspectGitHubCIV1`; delete workflow/event/required-job selection, V2 names, aliases, and compatibility dispatch.
- Preserve fresh visits, retained retry edits, editable reviews, accepted-answer recovery, independent phase retries, and exact candidate publication.
- Preserve other accepted-input rules and Temporal error categories; share identical checks without conflating different policies.
- Keep `operations` free of Temporal and activity implementations; keep `orchestrator` free of activity implementation imports.
- Use owning-package constants for domain values, filesystem conventions, and limits. External-contract tests use literal expectations.
- Keep design documents and plans uncommitted until user review. No commits or pushes are required to deliver this cleanup.

## Review Focus

- Removed CI selection fields must fail even when binding an already-parsed definition at runtime; they must never select another implementation. Task 1.
- A caller decoding an agent answer must not weaken the complete result contract for another caller. Task 2.
- Renaming configured steps must preserve execution semantics and derive phase/workspace identities from the configured names. Task 4.
- Lost push replies must validate the workspace/candidate identity before trusting a receipt, and must not rerun the agent. Tasks 4 and 5.
- A partial checkout copy containing destination symlinks must not write outside the checkout; contained relative/dangling links must survive. Task 5.

## File and interface map

| Files | Resulting responsibility |
| --- | --- |
| `internal/contracts/ci.go`, `temporal.go`; `internal/githubci/activity.go`, `checks.go`, `diagnostics.go` | One candidate-based CI contract and implementation |
| `internal/operations/contracts.go`, `values.go`, `bindings.go`, `results.go` | Operation declarations, field shapes, bindings, activity and complete result contracts |
| `internal/definition/operations.go`, `bindings.go`, `resolve.go` | Configured-step policy and graph validation using operation declarations |
| `internal/contracts/git.go`, `git_validation.go` | Shared Git values and pure validation |
| `internal/orchestrator/dispatch.go`, `code_visit.go` | Selected execution form, Temporal scheduling, code-visit sequence |
| `internal/gitops/activity.go`, `client.go`, `command.go` | Activity adapter, concrete Git dependency, process invocation |
| `internal/gitops/state.go`, `checkout.go`, `verify.go`, `commit.go`, `push.go`, `materialize.go`, `copy.go` | Git records, source preparation, verification, commit/publication recovery, private copying |
| `internal/agent/activity.go`, `implement.go`, `review.go`; `cmd/worker/config.go`, `register.go` | Narrow verifier consumption and dependency wiring |
| `README.md`, `docs/how-it-works.md` | Current architecture and navigation |

## Task 1: Keep one exact commit CI implementation named V1

**Files:** Modify `internal/contracts/{ci,temporal,vocabulary,operations}.go`, `internal/operations/{bindings,github_test}.go`, `cmd/worker/{register,config_test}.go`, `internal/orchestrator/{workflow_test,code_visit_git_test}.go`, `internal/githubci/{activity,diagnostics}.go`. Move the current `internal/githubci/commit_test.go` coverage into `activity_test.go`. Delete `internal/githubci/{commit,result}.go` and `internal/githubci/testdata/{runs,view,jobs}.json` after removing their old consumers.

**Interfaces:** Produce `contracts.CIInput{Invocation; Candidate CandidateRef}`, `githubci.Activities.Inspect(context.Context, contracts.CIInput) (contracts.CIResult, error)`, and `contracts.InspectGitHubCIActivity = "InspectGitHubCIV1"`. Remove `CommitCIInput`, `InspectCommit`, and `InspectGitHubCommitCIActivity`. Use `Activities{Client *Client}`; no artifact-store dependency is needed by CI.

- [x] **Add failing contract assertions.** Extend `internal/operations/github_test.go` so candidate-only CI binds `contracts.CIInput` and activity name `"InspectGitHubCIV1"`. For each of `"workflow"`, `"event"`, `"required_jobs"`, assert both step validation and `BuildInput` reject the extra field, individually and together. Add `TestCIActivityHasSingleRegistration` in `cmd/worker/config_test.go`: a worker fixture embedding `worker.Worker` and recording `RegisterActivityWithOptions` must record exactly `[]string{"InspectGitHubCIV1"}` for a descriptor advertising CI alone.

  ```go
  name, input, err := BuildInput(ci, contracts.Invocation{}, state)
  require.NoError(t, err)
  require.Equal(t, "InspectGitHubCIV1", name)
  require.IsType(t, contracts.CIInput{}, input)
  ```

- [x] **Run the focused tests.** Run `go test ./internal/operations ./cmd/worker -run 'TestGitHubOperationContracts|TestCIActivityHasSingleRegistration' -count=1`. Expect failure on the activity name, typed input, removed fields, or duplicate registration.
- [x] **Replace the old entry point with the current exact-commit implementation.** Move `InspectCommit` from `commit.go` into `activity.go` as `Inspect`, using the sole `CIInput`. Keep exact-commit outcome aggregation, annotations, logs, cancellation, and encoded-size bounds. Register only that activity. Remove `legacyCI` and its dispatch branch; `BuildInput` must reject unsupported fields instead of reconstructing an old payload.
- [x] **Remove unused CI contracts and fixtures.** Keep report fields `Status`, `Feedback`, `CandidateCommit`, `Results`, and `LogArtifact`. Remove report fields `Workflow`, `RunID`, `RunAttempt`, `RunURL`, `Jobs`, and type `CIJob`. Move diagnostic `runPage`/`run` into `diagnostics.go`, retaining only fields consumed there: `CheckSuiteID`, `ID`, `HeadSHA`, `Attempt`. Delete `runView`, job models, `summarize`, old tests/fixtures, and constants used exclusively by removed selection. Keep `FieldWorkflow`, which also names the request's workflow. Preserve shared CLI error coverage using the current exact-commit fake.
- [x] **Adapt current tests and pass the suite.** Keep the existing `TestCommitCI*` observable coverage under the sole `Inspect` entry point; remove the duplicate workflow-test CI registration. Assert marshaled reports contain no old workflow/run/job keys. Run `go test ./internal/contracts ./internal/operations ./internal/githubci ./internal/orchestrator ./cmd/worker -count=1`. Expect PASS. Search live code, tests, config, and current docs for `CommitCIInput`, `InspectCommit`, `InspectGitHubCIV2`, and `legacyCI`; remove remaining active references. Historical design records are unchanged.

## Task 2: Give operations and definition their own policies

**Files:** Create `internal/operations/{contracts,values}.go`, `internal/definition/{operations,operations_test}.go`. Modify `internal/operations/{bindings,results,checkout_test,github_test,instruction_files_test}.go`, `internal/definition/{bindings,resolve}.go`. Move `internal/contracts/operations_test.go` to `internal/operations/contracts_test.go`; delete `internal/contracts/operations.go`.

**Interfaces:** Produce `operations.Field{Kind string; Optional bool}`, `operations.ExecutionKind` with `ExecutionActivity` and `ExecutionCodeVisit`, and `operations.Contract{Activity string; Execution ExecutionKind; Inputs map[string]Field; Outputs map[string]string; ActivityOutputs map[string]string; Outcomes []string}`. Produce `Describe(contracts.Step) (Contract, error)`, `ValidateValue(string, json.RawMessage) error`, and definition-private `validateOperationStep(contracts.Step, map[string]contracts.WorkerDescriptor) error`. Existing decoder signatures stay unchanged.

- [x] **Move assertions to their owners and add result-isolation coverage.** Move schema-description tests to operations and worker/route/input configuration assertions to definition. Add `TestActivityAndOperationResultsAreDistinct`, using these assertions after obtaining an implementation descriptor and decoding a valid agent answer:

  ```go
  require.Equal(t, "candidate", descriptor.Outputs["candidate"])
  require.NotContains(t, descriptor.ActivityOutputs, "candidate")
  require.NotContains(t, descriptor.ActivityOutputs, "working_branch")
  raw := json.RawMessage(`{"outcome":"completed","summary":"done","commit_message":"fix: task"}`)
  _, completeErr := DecodeResult(step, raw)
  _, activityErr := DecodeActivityResult(step, raw)
  require.Error(t, completeErr)
  require.NoError(t, activityErr)
  ```

  Also assert independent descriptions and output maps remain independent when a returned map is mutated. Assert implementation/review use code-visit execution, and report/PR/CI use single-activity execution.
- [x] **Run the targeted tests before implementing.** Run `go test ./internal/operations ./internal/definition -count=1`. Expect unresolved new declarations or failed shape assertions.
- [x] **Relocate behavior without aliases.** Move operation schemas and JSON field-shape checks into operations. Declare full and activity output shapes separately, sharing construction of common fields and cloning maps where needed. Replace decoder map deletion with selection of the declared result shape. Move configured-step validation into definition and update its graph/binding consumers. Keep constants with their existing protocol owners. New CI fields need no special rejection branch: unknown-input validation handles them.
- [x] **Update callers and verify.** Replace `contracts.DescribeOperation`, `OperationContract`, and `ValidateOperationValue` references directly. Tests for configuration use definition, not an operations-to-definition test import that creates a cycle. Run `go test ./internal/contracts ./internal/operations ./internal/definition ./internal/api ./internal/repositoryworkflow ./internal/orchestrator -count=1`. Expect PASS; no compatibility forwarding functions remain.

## Task 3: Share Git value validation without activity dependencies

**Files:** Create `internal/contracts/{git_validation,git_validation_test}.go` and `internal/gitops/validation.go`; delete `internal/gitops/checkout_branch.go`. Modify `internal/gitops/{materialize,commit}.go`, `internal/definition/{resolve,request_test}.go`, `internal/githubpr/{activity,activity_test}.go`, `internal/githubci/{activity,activity_test}.go`, `internal/agent/{implement,review}.go`, `internal/orchestrator/code_visit.go`.

**Interfaces:** Produce `contracts.ValidateCommitMessage(string) error`, `ValidGitCommit(string) bool` for lowercase 40/64 hex, `ValidGitHubCommit(string) bool` for the existing 40-hex GitHub rule, `ParseGitHubURL(string) (*url.URL, error)` for common HTTPS/github.com/no-userinfo checks, and `GitHubRepositoryName(string) (string, error)` for the identical current PR/CI owner/repository policy. Introduce `contracts.GitValidationError{Message string}` implementing `Error() string` for invalid Git values and later verifier failures. Keep `ValidBranch` and existing SHA-length constants.

- [x] **Pin existing boundary behavior before moving checks.** Extend existing validation tests with literal URLs `https://github.com/a/b.git`, `https://github.com/a/.git`, and `https://github.com/a/%25repo.git`. The latter two currently pass submission and Git URL checks but fail PR/CI name extraction. Pin that distinction and query/fragment rejection. Pin lowercase 40/64 Git IDs versus the existing case-tolerant 40-hex GitHub rule. Run those characterization tests and expect PASS before extraction.
- [x] **Add shared-value tests and observe failure.** Add `TestGitValueValidation` and `TestCommitMessageValidation` for the produced functions. Commit messages must reject blank, NUL, invalid UTF-8, and 8193-byte values; accept a valid 8192-byte value. Test credential-bearing URLs and wrong hosts:

  ```go
  require.NoError(t, ValidateCommitMessage(strings.Repeat("x", 8192)))
  require.Error(t, ValidateCommitMessage(strings.Repeat("x", 8193)))
  require.Error(t, ValidateCommitMessage("fix\x00task"))
  require.False(t, ValidGitCommit(strings.Repeat("A", 40)))
  require.True(t, ValidGitHubCommit(strings.Repeat("A", 40)))
  ```

  Run `go test ./internal/contracts -run 'TestGit|TestCommitMessage' -count=1`; expect missing new functions or assertions to fail.
- [x] **Extract common checks and adapt consumers.** Common URL parsing must leave path/query/fragment policy to its explicit callers; strict PR/CI name extraction uses the shared stricter helper. Preserve the generic HTTP(S) input validator. Put Git-specific `validateRepository` and `validateCandidate` together in `gitops/validation.go`. Gitops continues translating pure validation failures to `InvalidGitOperation`; PR/CI retain their own categories. Agent answer validation and the orchestrator use the pure commit-message check. At the workflow error boundary, preserve the existing nonretryable Temporal `InvalidGitOperation` category for an invalid commit message. Remove `gitops.ValidateCommitMessage` and duplicate commit regex checks.
- [x] **Verify the extraction.** Run `go test ./internal/contracts ./internal/definition ./internal/gitops ./internal/githubpr ./internal/githubci ./internal/agent ./internal/orchestrator -count=1`. Expect PASS, including characterization tests. The orchestrator's production imports must no longer include gitops.

## Task 4: Execute the declared operation and validate its complete result

**Files:** Modify `internal/operations/{bindings,results}.go`, create `internal/operations/results_test.go`, modify `internal/orchestrator/{dispatch,code_visit,code_visit_test,workflow_test}.go`, and adapt `BuildInput` consumers in `internal/operations/{github_test,instruction_files_test}.go` and `internal/definition/resolve_test.go`.

**Interfaces:** Change `BuildInput(contracts.Step, contracts.Invocation, contracts.BindingState)` to return `(operations.Contract, any, error)` instead of an activity-name string. Produce `CompleteCodeResult(contracts.Step, contracts.StepResult, contracts.CandidateRef) (contracts.StepResult, error)`. Change the private executor to `executeCodeVisit(workflow.Context, contracts.Step, operations.Contract, workflow.ActivityOptions, contracts.Invocation, any, string) (contracts.StepResult, error)`. Define private `codeVisitInput{checkout contracts.CheckoutInput; bindAgent func(contracts.CandidateRef) any}` and `prepareCodeVisitInput(contracts.Invocation, string, any) (codeVisitInput, error)` in `code_visit.go` to normalize implementation/review inputs once.

- [x] **Add observable workflow coverage.** Extend `TestCodeVisitPhaseRetries` to assert a failed/exhausted push exposes no completed step result. Add `TestConfiguredStepNamesDoNotSelectBehavior`: rename the four configured nodes and all routes/references consistently, then assert the same activity order and matching renamed workspace identities. Exercise a report-only graph with no Git activities registered. Keep existing polling, cancellation, reviewer handoff, and phase retry coverage.
- [x] **Add complete-result assertions and run red.** In operations, assert `CompleteCodeResult` adds the literal `candidate` and `working_branch` exports, preserves summary/feedback/outcome, leaves its input exports unchanged, and rejects missing agent fields, extra fields, or an encoded complete result exceeding 65536 bytes. Run `go test ./internal/operations ./internal/orchestrator -count=1`; expect new interface or assertion failures.
- [x] **Use explicit execution selection and one code sequence.** Dispatch on the descriptor's execution kind, using its activity name for single-activity calls and the agent phase. Normalize typed code inputs in one helper, binding the prepared candidate only after checkout verification. Preserve phase IDs, options, timeouts, retry policies, and result identity checks. After a verified push, construct the full result through `CompleteCodeResult`, which copies exports, adds publication exports, and validates the encoded result with `DecodeResult`.
- [x] **Verify behavior and dependencies.** Run `go test ./internal/operations ./internal/definition ./internal/orchestrator -count=1`. Expect PASS. Inspect production imports with `go list -f '{{.ImportPath}} {{join .Imports " "}}' ./internal/operations ./internal/orchestrator`; operations has no Temporal/activity implementation imports and orchestrator imports no agent/Git/GitHub implementations.

## Task 5: Put checkout implementation recovery and copying together

**Files:** Create `internal/gitops/{client,state,verify,copy}.go`; modify `internal/gitops/{activity,command,checkout,materialize,commit,push}.go`; remove `internal/filetree/{copy,link}.go`. Update `internal/gitops/{activity_test,checkout_test,review_regression_test}.go`, `internal/agent/{activity,implement,review,activity_test,implementation_git_test}.go`, `internal/orchestrator/code_visit_git_test.go`, `cmd/worker/{config,config_test}.go`. Add `internal/gitops/copy_test.go` for copy behavior not already covered.

**Interfaces:** Produce `gitops.Client{GitEnv []string; AuthorName, AuthorEmail string}` and change `gitops.Activities` to `{Workspaces *workspace.Manager; Artifacts *artifact.Store; Client *Client}`. Produce `(*Client).VerifyCheckout(context.Context, contracts.CandidateRef, *workspace.Lease) error`, satisfying the existing `agent.CheckoutVerifier`. Private methods are `prepare(context.Context, contracts.CheckoutInput, string, *workspace.Lease) (contracts.CheckoutResult, error)`, `commit(context.Context, contracts.CommitInput, *workspace.Lease) (contracts.CommitResult, error)`, `push(context.Context, contracts.PushInput, *workspace.Lease) (contracts.PushResult, error)`, and `validatePush(contracts.PushInput, *workspace.Lease) error`. Preserve activity entry-point signatures.

- [x] **Extend recovery coverage at the existing seams.** Preserve existing literal record formats in fixture assertions: `initialization.json`, `prepared-source.json`, `factory-state.json`, and `intents/standalone/<phase-step>-<visit>.json`. Extend push lost-reply coverage to change candidate/workspace identity after a saved receipt and assert rejection before receipt reuse. Add worker-wiring assertions that the agent verifier is `c.Git.Client`. Assert invalid verifier state maps to Temporal type `"InvalidGitOperation"` at the agent entry point, while cancellation and operational errors remain identifiable.
- [x] **Pin copy recovery behavior before moving it.** Add a checkout-preparation test where a partially copied destination contains a symlink to an outside sentinel; the sentinel must remain unchanged and the destination must become the copied file. Retain contained relative and dangling link coverage. Add escaping-link and cycle cases with the same current behavior. Run `go test ./internal/gitops ./internal/agent ./cmd/worker -count=1` and expect baseline behavioral tests to pass; new client-wiring assertions fail until extraction.
- [x] **Concentrate record ownership without changing formats.** Move `repositoryState`, `preparation`, `commitIntent`, their path constants, atomic JSON I/O, reading, and identity checks into `state.go`. Preserve all field names, JSON capitalization/tags, sidecar locations, input digests, and initialization ordering. Keep `readState`, `readCandidate`, `statePath`, `candidateStatePath`, `saveJSON`, and `checkCandidate` as package-private implementation helpers. Add `readPreparation(path, digest string) (preparation, bool, error)` and `readCommitIntent(path, digest string) (commitIntent, bool, error)` there; each returns false only when absent and rejects mismatched digests. Keep the literal `standalone` scope in paths/refs, but remove the redundant scope argument from the private commit method.
- [x] **Extract the concrete Git implementation.** Move command configuration/execution and the preparation, verification, commit, push, materialization, and stage-check bodies onto `Client`. `verifyCandidate` is private. Git core failures use ordinary errors and `GitValidationError`; Temporal conversion remains in activity entry points and the agent's verifier call adapter. Entry points retain leases and receipts. Preserve checkout input validation before workspace mutation and push state/candidate validation before receipt lookup; `validatePush` performs that pre-receipt guard. Do not move receipt lookup ahead of existing guards.
- [x] **Localize the single-caller copy helper and wire consumers.** In `gitops/copy.go`, rename the existing implementations to `copyCheckoutTree(source, destination string) error` and `validateCheckoutLink(root, name, target string) error`. Name `maxCheckoutLinkTraversals = 40` and preserve the algorithm. Delete filetree and its imports. Wire one concrete Client into Git activities and `agent.Checkouts`; update test fixtures directly without aliases or forwarding methods. Keep `internal/process.Run` shared by its existing three consumers; leave session setup and artifact storage with their owners.
- [x] **Verify all affected seams.** Run `go test ./internal/gitops ./internal/agent ./internal/orchestrator ./internal/workspace ./internal/harness ./internal/repositoryworkflow ./cmd/worker -count=1`. Expect PASS. Check Git core files for Temporal imports; only activity-adapter code may use Temporal. Check there are no filetree imports or activity receivers implementing checkout verification. No new public `pkg` or generic utility package is introduced.

## Task 6: Update the code map and verify the complete cleanup

**Files:** Modify `README.md` and `docs/how-it-works.md`; update `tests/integration/factory_test.go` only if the sole CI type/name requires it. Use the existing `.github/workflows/ci.yml` verification commands and `scripts/ci-integration.sh`.

**Interfaces:** No new production interface. Current documentation points to the final implementation paths.

- [x] **Update current architecture documentation.** Explain configured steps, fixed operations, and retried activities, using the existing software-change graph as the example. Give each package its own responsibility row. Name workflow fetch, preparation staging, persistent visit checkout, prepared source, committed candidate, and expected remote tip consistently. Document only exact-commit CI under `InspectGitHubCIV1`. Explain why process is shared and checkout copying is private. Preserve historical design/verification records.
- [x] **Check format and imports.** Run `gofmt -l cmd internal tests/integration` and `git diff --check`; expect no output. Inspect production imports and search active sources for removed CI symbols, filetree, and relocated contract functions; expect no stale references. Read every changed public function comment for its owning responsibility.
- [x] **Run the full Go checks once.** Run `go test ./... -timeout 90s`, `go test -race ./internal/... -timeout 90s`, and `go vet ./...`. Expect successful exit for all. Broaden or repeat only after new changes, failures, or unresolved concerns.
- [x] **Validate Compose and run the isolated integration probe.** Run `docker compose -f compose.yaml -f compose.mock.yaml config --quiet`. Validate `tests/ci/compose.yaml` with task-local placeholder `FACTORY_IMAGE` and `FACTORY_TEST_IMAGE` values. If Docker is available, run `scripts/ci-integration.sh`; it owns and cleans only its isolated namespace. Require fresh-workspace, retry, publication, and replay checks for newly created executions to pass. Record unavailable environment checks explicitly.
- [x] **Review the resulting diff and hand off.** Use the selected execution workflow's independent review and resolve substantive findings. Verify the six ownership changes against the spec and report concrete checks and any remaining limitations. Leave the design, plan, current architecture docs, and implementation reviewable in the working tree. No old CI adapters, version aliases, duplicate repository abstractions, or unused utility packages remain.
