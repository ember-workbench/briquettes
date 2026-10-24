# Task Details and Agent Commits Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** Separate task title/description and retain coder/reviewer explanations in every successful visit's Git commit.

**Architecture:** Replace task and commit-title contracts together across the configured workflow, callers, agent schemas, and operation vocabulary. Compose full messages in the shared code-visit path and retain the existing mechanical Git commit/push and durable intent recovery boundaries.

**Tech Stack:** Go, Temporal, embedded JavaScript dashboard, YAML workflow configuration, JSON Schema, OpenAPI, standard Git CLI.

**Spec:** [Agreed design](../specs/2026-10-24-task-details-and-agent-commits-design.md).

## Global Constraints

- Required `task_title`, optional `task_description`; no legacy submission aliases.
- Required `commit_title` for implementation/review; reports remain without commits.
- Commit title: nonblank, single-line UTF-8, at most 256 bytes, without NUL bytes.
- Summary and review feedback: independent 16 KiB budgets; complete commit: 34 KiB maximum.
- Every successful implementation/review visit creates a commit; retries recover it.
- REST and A2A envelopes, database schema, dependencies, and workflow routing stay unchanged.
- Use named constants in owning packages and literal expected values in contract tests.
- Upgrade callers/configuration/workers together after draining old runs; no old replay guarantee.

## Review Focus

1. Title-only submissions must work through dashboard, REST, CLI, and A2A (Tasks 1, 4).
2. Multiline Unicode descriptions and bodies must survive prompts and Git without shell interpretation (Tasks 1–3).
3. Maximum-length summary plus feedback must fit; invalid and oversize messages must fail explicitly (Task 2).
4. Empty commits must advance HEAD exactly once despite commit/push retry and recovery (Tasks 3, 4).
5. Review approval publishes a new SHA; preserve exact-SHA input validation and do not mislabel earlier CI as checks on that SHA (Tasks 3, 4).

## File responsibilities

- `api/openapi.yaml`: submission examples and documented workflow input usage.
- `internal/operations/{vocabulary,contracts}.go`: binding/result field names.
- `internal/agent/{messages,prompt,implement,review}.go`, `schemas/*.json`: task context, structured responses, validation.
- New `internal/gitops/commit_message.go`: title validation and bounded full-message composition; no agent dependencies.
- `internal/orchestrator/code_visit.go`: extract accepted result fields and compose the mechanical message.
- `internal/gitops/{value_validation,commit}.go`: full-message ceiling and unconditional commit preparation.
- `internal/dashboard/static/{app,render,output}.mjs`: form, run labels, result display.
- `cmd/submit/main.go`: explicit task title/description flags.
- Production/integration workflow YAML, report fixtures, harness mocks, focused tests, and current documentation: update consumers and examples.

### Task 1: Split task input across prompts and submission surfaces

**Files:** Modify `api/openapi.yaml`, `config/workflow-templates/software-change.yaml`,
`internal/operations/vocabulary.go`, `internal/operations/contracts.go`,
`internal/agent/messages.go`, `internal/agent/prompt.go`, `cmd/submit/main.go`,
`internal/dashboard/static/app.mjs`, `internal/dashboard/static/render.mjs`.
Update corresponding tests in `internal/{definition,agent,api,dashboard}`,
`cmd/submit/client_test.go`, and all test workflow definitions under `tests/`.

**Interfaces:** `agent.AgentContext.TaskTitle string` (`task_title`) and
`TaskDescription string` (`task_description,omitempty`) replace `Task`.
`operations.FieldTaskTitle`/`FieldTaskDescription` replace `FieldTask`.
All `agent.run` contracts require a title and allow an optional description.
CLI consumes `--title` and optional `--description` and submits those same keys.

- [x] Update the OpenAPI submission example first; retain `inputs` as a string map.
- [x] Add failing tests: `TestBuildPromptTaskDetails` asserts a title-only prompt
  contains `Task title:\nFix login` and no description section; a detailed prompt
  contains `Task description:\nFirst line\n第二行`. Cover implementation and review
  prompt contexts and blank optional descriptions.
- [x] Add resolution/wire cases accepting `{task_title: "Fix login"}` with a valid
  branch, accepting description, rejecting missing/blank title and undeclared
  legacy `task`. Add a CLI input-construction helper with signature
  `taskInputs(title, description, branch, issueURL string) map[string]string` so
  explicit flag mapping is testable without invoking the process-global flag parser.
- [x] Add dashboard assertions for title INPUT, optional description TEXTAREA,
  title-first order, posted values, and historical `task` label fallback.
- [x] Run `go test ./internal/definition ./internal/agent ./internal/api ./cmd/submit`
  and `node --test internal/dashboard/*.test.mjs`; confirm new tests fail on old contracts.
- [x] Implement the new fields/bindings and CLI helper. Reject leftover positional
  arguments with usage guidance. Set optional description bindings to default `""`
  in both agent steps. Bind PR `title` to `inputs.task_title`; leave body bound to
  implementation summary. Update production, integration, and report fixture inputs.
- [x] Run `go generate ./api` and rerun focused Go/JavaScript tests; expect success.
- [x] Commit: `feat(tasks): separate task titles and descriptions`.

### Task 2: Build commit messages from structured agent results

**Files:** Create `internal/gitops/commit_message.go` and its test. Modify
`internal/gitops/value_validation.go`, `internal/agent/{messages,implement,review,prompt}.go`,
`internal/agent/schemas/{implementation,review}.json`,
`internal/operations/{vocabulary,contracts}.go`, `internal/orchestrator/code_visit.go`,
`internal/harness/mock.go`, `internal/dashboard/static/output.mjs`, and their tests.

**Interfaces:** `CommitTitle string` (`commit_title`) replaces agent result
`CommitMessage`. `operations.FieldCommitTitle` replaces its agent export name;
mechanical `gitops.CommitInput.CommitMessage` stays a complete message.
`gitops.ValidateCommitTitle(title string) error` validates subjects.
`gitops.FormatCommitMessage(title, summary, feedback string) (string, error)` returns
the bounded message, with no dependencies on agent packages.

- [x] Add `TestFormatCommitMessage` asserting exact output
  `fix(auth): preserve redirect\n\nSummary:\nPreserved destination.\n\nReview feedback:\nAdd expiry coverage.`
  and omission of the feedback section when feedback is empty/blank. Preserve
  multiline body contents; trim only surrounding whitespace.
- [x] Add cases rejecting blank/newline/CR/NUL/invalid UTF-8 titles, titles over
  256 bytes, invalid body UTF-8/NUL, blank summary, and complete messages over
  34816 bytes. Assert two 16384-byte bodies plus a 256-byte title fit without loss.
- [x] Add agent/schema/result tests requiring `commit_title`, rejecting old
  `commit_message`, retaining summary and feedback, and leaving report responses
  unchanged. Add shared workflow cases asserting the exact message sent to Commit
  for both coder and reviewer. Historical display still recognizes old output.
- [x] Run `go test ./internal/gitops ./internal/agent ./internal/operations ./internal/orchestrator`
  and dashboard tests; confirm the new expectations fail before implementation.
- [x] Implement the interfaces. Agent validation uses the title validator and
  existing independent summary/feedback budgets. Add named `CommitTitleLimit = 256`
  and change `CommitMessageLimit` to `34 * 1024`; keep summary and feedback budgets
  in their owning agent package. The formatter validates the complete result with
  `ValidateCommitMessage`. Shared code-visit execution reads title, summary, and
  optional returned feedback, formats once, then invokes the mechanical commit.
- [x] Update response schemas, prompt guidance, mock responses, operation exports,
  and consumers. Do not introduce a redundant agent-authored commit body.
- [x] Rerun the focused tests; expect success.
- [x] Commit: `feat(agents): retain summaries and feedback in commit bodies`.

### Task 3: Always create a commit while retaining retry recovery

**Files:** Modify `internal/gitops/commit.go`, `internal/gitops/activity_test.go`,
`internal/agent/activity_test.go`, `internal/orchestrator/code_visit_test.go`, and
`internal/orchestrator/workflow_test.go`.

**Interfaces:** Keep `CommitInput`/`CommitResult` and saved intent shape unchanged.
Each new visit creates a child of its prepared parent even when trees match;
repeated calls for the same accepted intent return that same child.

- [x] Add `TestCommitUnchangedTreeCreatesOneChild`: assert child SHA differs from
  parent, tree equals parent tree, parent link is exact, and `git show -s --format=%B`
  contains the expected subject/body. Retry and assert the same SHA and one child.
- [x] Extend recovery tests for a prepared empty commit, branch advanced before
  retry, and failed push followed by retry; assert no duplicate commits or agent
  calls. Retain digest mismatch and dirty/untracked workspace rejection cases.
- [x] Extend reviewer tests for approval and rejection with no edits, plus actual
  reviewer edits. Assert summaries/feedback are committed and the published SHA is
  exported. Assert mismatched pre-review CI SHA is still rejected.
- [x] Run `go test ./internal/gitops ./internal/agent ./internal/orchestrator`;
  confirm unchanged-tree expectations fail with the current parent-reuse logic.
- [x] Remove the unchanged-tree skip in `Client.commit`; always call `commit-tree`
  for a new intent, pin it, save its identity, and advance the branch using existing
  recovery protections. No `--allow-empty` flag is needed for `commit-tree`.
- [x] Rerun those packages; expect success. Confirm workflow routing is unchanged:
  reviewer approval finishes after publishing its commit; earlier CI belongs to
  the input candidate, not this new head. Do not introduce a re-review loop.
- [x] Commit: `feat(git): create a commit for every completed code visit`.

### Task 4: Verify the combined path and document deployment

**Files:** Modify `tests/integration/{factory,compose,isolation}_test.go`,
`tests/integration/config/workflow-templates/*.yaml`, `README.md`, and
`docs/workflow-contract.md`; update remaining affected fixtures and consumer tests.

**Interfaces:** REST and A2A both use the new input map; generated transport
envelopes remain unchanged. Live deployment requires draining old executions.

- [x] Extend REST/A2A integration submissions with a short title and optional
  detailed description. Assert accepted snapshots, final task outcome, PR title,
  and summary-based PR body. Include a title-only submission.
- [x] Inspect generated Git history: assert implementation and review commit
  subjects/bodies, a no-edit review child, and stable SHA across the fixture's
  deliberately failed first push. Keep report recovery/isolation coverage working.
- [x] Update documentation with CLI flags, REST/A2A inputs, agent result exports,
  prompt contents, exact commit body format, empty-commit behavior, and the
  pre-review CI/new-head limitation. Document coordinated upgrade after draining
  old runs; do not claim old in-flight workflows can replay under new contracts.
- [x] Run `go generate ./api`; inspect `git diff -- api pkg/factoryapi` for expected
  changes only. Repeat generation and confirm no further generated differences.
- [x] Run `go test ./...`, `go test -race ./internal/... ./pkg/... ./cmd/...`,
  `node --test internal/dashboard/*.test.mjs`, and `scripts/ci-integration.sh`.
  Require successful exits; report any unavailable environment checks explicitly.
- [x] Search active source/config/examples for remaining `commit_message`,
  `inputs.task`, and `FieldTask` uses. Retain only mechanical full-message fields,
  intentional historical display fallbacks, and historical design records.
- [x] Commit: `test(tasks): verify task details and agent commit history`.

## Handoff and self-review

The four tasks cover prompt inputs, caller contracts, message composition, empty
commit persistence, retries, and combined transport behavior. They intentionally
leave routing and post-review CI policy unchanged. Implementation completed and verified on this branch (see the dated verification
record). The contract migration was committed as one focused feature because its
callers, fixtures, and result contracts change together. Implementation branch:
`feat/task-details-and-agent-commits`.
