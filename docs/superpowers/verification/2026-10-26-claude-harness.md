# Claude harness verification

Branch: `feat/claude-harness`, based on `1dfa4e9`.

## Delivered behavior

- Factory providers are `codex` and `claude`; the latter uses the existing Ollama
  gateway URL and placeholder bearer token. Existing worker defaults stay Codex.
- Configured Claude supports frozen model, effort, provider and HTTP MCP selections
  in private invocation files. Environment and native/checkout configuration do
  not replace the selected settings. Mock execution requires no external keys.
- Claude stream-json is captured with its own source/version. A bounded reader
  retains terminal structured output without buffering the full transcript.
- Both harnesses produce typed common message/tool/command/files/reasoning/search/
  plan/error payloads. Dashboard extraction has no provider-specific branches.
- Migration 000004 deliberately clears previous API history/job projections and
  resets collection cutoff, while preserving publication cursors. It is one-time
  and irreversible; neither a repair job nor old-payload translation is added.

## Verification evidence

| Check | Result |
| --- | --- |
| `go test ./...` after review fixes | Passed |
| `go test -race ./...` after review fixes | Passed |
| `node --test internal/dashboard/*.test.mjs` | 75 passed, 0 failed |
| `scripts/ci-go.sh` | Passed: Linux Go tests, race tests, and vet |
| `scripts/ci-integration.sh` final rerun | Passed: runtime image build, worker recovery, child-process termination, isolated history volumes, report upload recovery |
| `gofmt -l api cmd internal pkg tests/integration` | No unformatted files |
| `git diff --check` | Clean |
| Pinned OpenAPI generation compared with checked-in generated code | Identical |

After removing the dedicated one-off reset tests, `go test ./internal/migrations
./internal/history/postgres` passed against the existing suite.

The existing PostgreSQL suite applies all migrations to disposable databases and
verifies normal ingestion and queries afterward. The dedicated reset-migration
fixtures were removed at the user's request: this is a one-off early-development
cleanup, not a permanent historical-data migration feature. A fake Claude CLI passes the
representative fixture through capture, the generated HTTP client/API, original
persistence, normalization, usage reduction and answer acceptance. Original CLI
bytes are compared exactly. Tests make no real model calls.

The first full container run exposed an outdated test fixture using native
`item.output`, instead of Codex's `item.aggregated_output`. Normalization correctly
discarded that unknown field. Correcting the fixture restored its intended large
normalized-output/reference coverage; the full container suite was rerun green.

## Independent review and fixes

One fresh reviewer checked the complete working-tree change against the approved
plan, design and AGENTS.md. It found no critical issues and one important defect:
reprocessing a tool call after its result, or receiving results first, lost the
call name/input. Regression tests failed before the fix and passed afterward.
The common phase merge now uses source sequence independently of publication
order, retaining the newest phase's status/output and earlier call metadata.

The reviewer also identified missing configuration-isolation test scenarios.
Added coverage seeds conflicting native/checkout settings and MCP files, forwards
hostile Anthropic/effort variables, checks concurrent Claude session cleanup, and
proves missing model/MCP credentials prevent CLI launch. Existing guards pass
these tests; no extra production change was necessary. No findings are deferred.

## Execution rulings and limits

- Used a regular feature branch, as the user requested, instead of an isolated
  worktree. This means branch isolation relies on the existing checkout.
- Consolidated commits at integration because the session's stale filesystem
  sandbox blocked normal git-index writes. This trades per-task commit granularity
  for completing the feature without repeated routine approval interruptions.
- Generated API code into a temporary output destination and applied the exact
  generated diff because shell writes to the project were restricted. Byte
  comparison verifies that no hand-maintained generated-code divergence exists.
- Treated missing isolation coverage as important rather than optional polish:
  credential and provider routing regressions need behavioral protection. Added
  tests pass, so there is no associated deferred risk.
- Kept the existing reviewer built-in permission policy and deployment-owned
  sandbox boundary. This is not stronger filesystem enforcement of read-only
  behavior.
- Did not probe the working gateway or discover model availability, as requested.
  Live `glm-5.3` invocation remains unverified by this change.
- Did not restore or translate historical payloads: the user chose a fresh start.
  The reset's down migration cannot recover deleted data.

No live database migration, cluster deployment, push or merge was performed.
Finish existing work and drain worker outboxes before the coordinated rollout;
stop old API/collector instances, apply migrations and start matching services.
The disposable test resources were removed by their owning scripts.
