# Task details and agent commits verification

Branch: `feat/task-details-and-agent-commits`.

## Result

Required `task_title` and optional `task_description` now flow through submission,
workflow bindings, and agent prompts. Code agents return `commit_title`; application
code assembles the summary and any returned review feedback into the commit body.
Successful coder/reviewer visits always produce a commit, including unchanged trees.
Saved intents recover the same commit across retries. Reports do not commit.

## Checks

- `go test ./...`: passed.
- `go test -race ./internal/... ./pkg/... ./cmd/...`: passed.
- `node --test internal/dashboard/*.test.mjs`: 27 passed.
- `go vet ./...`: passed.
- `go generate ./api`: repeated generation produced identical diffs.
- `scripts/ci-integration.sh`: passed; isolated containers, images and volumes cleaned up.
- `git diff --check`: passed.
- Independent whole-change review: no actionable issues.

New regression tests were first observed failing for missing task context/CLI
interfaces, dashboard field order, missing message formatting, subject-only
mechanical messages, and unchanged-tree parent reuse. The final tests cover
multiline Unicode/literal shell-like content, message limits, new empty children,
commit-intent recovery before branch advancement, and lost replies/push retries.
The real Git workflow test verifies both rejection and approval review messages
and four distinct coder/reviewer commits. Docker integration verifies REST with
description, A2A title-only submission, exact PR title/body, empty review commit,
worker restart recovery, rejected first push, and Temporal replay of new runs.

## Implementation decisions and boundaries

Work stayed in the existing checkout on a dedicated branch; no separate worktree
was created. The contract migration uses one focused commit rather than
intermediate commits containing mixed contract versions. The mock reviewer's Git
volume is writable because successful reviews now publish new commits.

The approved compatibility boundary requires draining old runs and upgrading
callers/configuration/workers together. Historical display fallbacks remain.
CI still runs before review; its result does not certify the new review SHA.
The existing 64 KiB encoded operation-result limit remains independent of the
34 KiB Git-message limit; heavy JSON escaping can still hit that ceiling.
Preexisting JSON malformed-UTF-8 replacement behavior is unchanged. Report test
fixtures retain their narrow declared workflow inputs while the report operation
accepts the new task context. No database change or new dependency was needed.
