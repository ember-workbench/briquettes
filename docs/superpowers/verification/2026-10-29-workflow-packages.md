# Workflow package refactor verification

Date: 2026-10-29. Branch: `refactor/workflow-packages-inline`.
Baseline: `34524d95d1f289680bb3cecf6236cc426a4def44`.

## Implemented boundaries

Concrete workflow step packages own typed inputs/results, semantic validation,
prompts/schema, execution, activities and completion metadata. Generic agent
execution accepts a complete prompt and schema. `workflows/agentinvocation` owns
capture/heartbeat around a call; the step owns its lease and acceptance.
`workflows/orchestrator` remains the graph interpreter. Private code-visit
sequencing preserves checkout → agent → commit → push and independent retries.

Plans and executions live under workflows. API transport delegates application
submission/status/cancellation/detail to `api/executions`. All application SQL,
connection ownership and migrations live under `api/database`; only the API
runtime and explicit maintenance commands access that database. Events and their
Temporal adapter consume registered phase metadata rather than concrete role lists.
The worker host owns admission, cancellation and joining admitted activity cleanup.
Standalone Git/process support lives in `pkg`.

Application wire, SQL and dashboard terminology now uses execution. Collected
Temporal executions have separate correlation IDs; raw provider `temporal.run_id`
retains SDK meaning. Migration 6 clears incompatible data and preserves the event
publication counter. SQL migrations 1–5 remain byte-for-byte unchanged.

## Executed checks

- Focused Go checks for each implementation stage passed, including worker race,
  database atomicity/cancellation, frozen snapshot and literal identity contracts.
- Final `node --test internal/dashboard/*.test.mjs`: **73 passed**.
- Pinned artwork dependency installed with `npm ci --ignore-scripts`;
  `npm --prefix internal/dashboard/artwork run check`: passed.
- `go generate ./api`: passed; generated SHA unchanged on a second generation.
- `gofmt -l internal cmd pkg`, `git diff --check`: clean.
- `docker compose config --quiet`: passed.
- `scripts/ci-integration.sh`: passed; integration package completed in 140.660s.
  Includes mock workflow recovery, duplicate submission, retained/private volumes,
  container child shutdown, accepted-report publication recovery and Temporal replay.
- `scripts/ci-go.sh`: passed with exit 0, including all-package tests, race checks
  for internal/pkg/cmd, and `go vet ./...`. Final API/CLI copy checks also passed.
- Dependency inspection: public Git/process have no internal dependencies; generic
  agent has no workflow/Temporal dependency; events have no API/database dependency;
  worker/orchestrator have no application database dependency. CLI has no API service
  import. It still imports workflow execution models, whose input validation reaches
  Git integration and thus Temporal types; importing these types constructs no runtime.
- Applied migrations 000001–000005 compared against the pre-cutover commit: unchanged.
  Fresh schema 6 and populated schema 5 → 6/down/up tests passed.

## Independent review and fixes

One fresh `gpt-6-astra` reviewer inspected the complete working tree against the
baseline, including staged/untracked changes while signing was blocked. The review
covered presence/null handling, acceptance versus completion, concurrent/uncertain
submission, shutdown ordering, and identity propagation. No unresolved critical
findings were reported.

Important findings were reproduced before fixing:

- Projection identity collision from a late private-variable rename: compilation
  failed; application `executionID` and `temporalExecutionID` are now distinct.
- `TestReviewFeedbackPresenceBeforeAcceptance`: missing/null feedback failed before
  the fix; owner validation now rejects it before durable acceptance. Explicit empty
  feedback remains valid for approval. Repeated calls verify rejected responses do
  not skip model invocation and accepted responses do.
- `TestReportResultRejectsInvalidArtifact` and
  `TestCheckReportContractRejectsInvalidEvidence`: empty/invalid references and check
  evidence failed before adding owner semantic validators. Review reuses CI's type.
- `TestRejectExplicitNullPolicy`: all four null fields failed in both defaults and
  step overrides; present null is now rejected while omitted values inherit normally.

The integration run initially found embedded JavaScript probes still using the old
workspace path and application ID field. They now use `executions`/`execution_id`;
the repeated integration run passed. Vet found unkeyed Git validation-error literals
after moving formatting across a package boundary; these now use named fields.
Two minor public-copy findings were corrected under the explicit terminology scope.
No review minors remain deferred.

## Decisions and limits

The implementation ledger's rulings are retained below so its ignored workspace
can be removed after commits without losing design decisions.

- Ruling: managed worktree f218 is outside writable roots; use a dedicated branch in the writable checkout after actual write denial — avoids repeated escalations; work is isolated by branch rather than a second checkout.
- Task 2: Ruling: move shared identity/result/plan models now; move frozen Snapshot with catalog extraction because definition currently owns both and moving Snapshot alone creates an import cycle — same target ownership, different necessary move boundary.
- Task 3: Ruling: preserve cross-step agent recovery scenarios in a test-only integration fixture adapter over real owning activities; no production alias or aggregate role dispatcher retained.
- Task 3: Ruling: move obsolete instruction-file fixtures out of slug-project now because typed owning inputs no longer expose removed instruction-file support; existing tests use inline fixture templates.
- Task 3: Ruling: inject demo agent responder in cmd/worker; role/schema fixture behavior lives in workflows/fixtures, not shared harness request fields.
- Task 4: Ruling: remove obsolete repository loader/path packages and Git-source snapshot fields now rather than preserving a bridge; no active production caller remains, and field removal is part of approved cleanup.
- Task 4: Ruling: remove Temporal visit-limit legacy replay branch/test because user explicitly excludes backwards compatibility; current visit-limit failure semantics are retained.
- Task 5 prerequisite correction: user identified confusing activity/helper/test package boundaries. Ruling: remove agentactivity and both catch-all test packages; owner-local task/prompt/response rules, narrow consumer interfaces, workflow agentinvocation owns only heartbeat/capture/call; private scheduling names its responsibility. This restores the approved cohesive ownership rather than preserving the extraction mistakes.
- Task 6: Ruling: move SQL implementation directly to api/database during the events move, instead of temporarily creating events/postgres — preserves agreed API ownership throughout; connection/migration/service consolidation remains Task 7. Application StoredExecution, filters/pages, Visit and Attempt now belong to workflows/executions; Temporal source observations remain events-owned.
- Task 7: Ruling: embedded ordered SQL lives under api/database/migrations/sql; next migration must be created there, not the obsolete db/migrations path in Task 8's original brief — the migration owner moved as planned; old SQL content remains immutable.
- Task 8: Ruling: aggregate execution detail uses /api/executions/{id}/detail, leaving /events and /events/stream for the existing feed — avoids colliding two different response contracts during history→events terminology cleanup; clients move together, with no legacy alias.
- Task 8: Ruling: migration 000006 explicitly discards incompatible format-dependent rows in both directions and preserves the publication counter — permitted no-compatibility cutover, with no application decoder shims; documented in docs/events.md.
- Task 9: Ruling: generic CLI exit status follows execution lifecycle, removing the hardcoded changes_requested→exit2 special case — workflow business outcomes remain in structured output, and CLI no longer imports a concrete review step/Temporal SDK; callers relying on exit2 must read the outcome explicitly.
- Task 9: Ruling: review the complete working tree against baseline 34524d9, including staged Task 8 and uncommitted Task 9 — configured 1Password signing failed, so HEAD alone excludes verified work; reviewer must inspect untracked source files too. Cost if wrong: review would omit the contract cutover.
- Final: Ruling: correct the two minor terminology/copy findings as part of the user's explicit request to rename run to execution throughout and remove one-off leftovers — that scope takes precedence over skill advice to defer minor findings. Cost if wrong: small additional response-text changes; no structural behavior change.
- Final: Ruling: old replay/wire/outbox/queue compatibility remains excluded — approved coordinated cutover; old deployments must upgrade together and discard incompatible outboxes.
- Final: Ruling: migration 6's reset remains intentional — approved no-compatibility design; incompatible pre-cutover application data is discarded, with publication cursors preserved.
- Final: Ruling: hypothetical non-agent.run agent tab behavior is deferred — all current registered agent steps use agent.run; a new operation would need matching UI capability support.
- Final: Ruling: real model/GitHub credential-backed tests are outside local mock verification — no real credentials or user repository effects are needed; provider/deployment behavior remains unverified.

Real credential-backed model/GitHub execution, deployed log retention, physical
mobile-device UI checks and hardware power-loss durability were not exercised.
No running legacy workflows, old-wire compatibility or queue migration is supported
by this approved cutover. No shared-branch merge, push or deployment was performed.
Configured 1Password signing initially expired; retry succeeded for commit f2766f6
without bypassing signing. The cleanup commit containing this report completes the local branch.

## Final candidate ownership update

The user approved consolidating the workflow candidate lifecycle rather than
retaining an intermediate Git integration package. `internal/gitops` is removed.
`workflows/steps/codevisit` now owns candidate identity, preparation, publication
recovery, activity wire types/names, leases/receipts and the shared phase sequence.
The independent GitHub URL/repository-name/exact-SHA rules live in `pkg/github`;
generic Git/process mechanics remain in `pkg/git` and `pkg/process`.

Recovery and activity implementations/tests were preserved under their owning
component. Wire JSON, activity names, error categories and full-input receipt
digests remain the same. There are no forwarding aliases or temporary request
adapter types. Current architecture diagrams and source links reflect this owner.

A fresh independent review of this follow-up against `35f75da` reported no critical,
important or minor findings. Static checks confirm no retired package imports or
cycles, documented handwritten exports, consistent imports, no internal dependencies
in public support packages, and no Temporal/API implementation dependencies in the
submit client. Earlier statements above about `gitops` or the CLI's indirect
Temporal dependency describe the earlier implementation and are superseded here.

Final follow-up verification passed: `scripts/ci-go.sh` exited 0 for the full Go
suite, race checks and vet. `scripts/ci-integration.sh` exited 0; mock execution,
worker replacement, private-volume capture, accepted-report recovery and Temporal
replay completed in 140.370s. Import/comment/dependency checks and current local
documentation links are clean. No SQL migration or generated wire contract changed
in this consolidation. Migration 7 remains checked in and has not been applied to
the user's database.

## Shared configuration/auth ownership cleanup

Shared bearer protocol/settings now live in `internal/api/auth`; agent settings,
validation and resolution live in `internal/agent/config`. The flat sibling
packages are removed without forwarding aliases. Consumers import the independently
usable child packages rather than the API server or agent executor implementations.

Owner-level configuration tests now cover Codex and Claude effort validation,
execution defaults/custom policies, explicit false/empty choices, overrides,
provider/tool detachment, invalid selections and protected credential references.
Catalog snapshot/startup integration and native harness translation tests remain
with their respective consumers. The old Claude-only configuration test file is
replaced by shared resolution, execution-policy and validation test files.

Go 1.27's targeted `embedlit` fixes were applied to handwritten literals. Generated
code, OpenAPI, dependencies and SQL migrations were unchanged. A final
`go fix -diff -embedlit ./...` reports no changes. Full `go test -p 1 ./...`, race
checks of agent/configuration/auth/harness/catalog/capture/worker/submit consumers,
and `go vet ./...` passed. Import formatting, exported documentation and current
local documentation links also pass their checks.
