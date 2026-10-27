# Persisted plans and run API verification

## Delivered behavior

Application submission uses runs throughout. Every new run has a saved plan with
supplied inputs and a frozen resolved execution snapshot. Persistence precedes
the existing synchronous engine start; retries reuse the saved identity/settings.
There is no dispatcher, lease, new retry worker or compatibility layer.

Run list/detail/history use the same Run schema. Backend presentation supplies
operation/phase and visit state. Normal history no longer exposes scheduler
activity IDs/types, provider execution coordinates or engine-shaped pending
snapshots. Captured source diagnostics remain opaque and inspectable.

Producer ingestion is POST /api/events with events batches and event_ids receipts.
Artifact upload is POST /api/runs/{id}/artifacts. Both retain authentication.
Saved/live output and cursor-resumable SSE retain their existing behavior.

## Database boundary

Migration 000005 resets application execution/history data; it does not wipe
Temporal persistence, unrelated data, migration tracking or publication counters.
Plan linkage is NOT NULL with a foreign key and index, not unique. Database
constraints reject orphaned runs and history. Unknown runs are excluded from
intake/collection. No shared/live database migration was run during development;
reset checks use isolated PostgreSQL schemas/containers.

## Evidence

- Baseline Go contract/API/client packages passed before implementation.
- Run-route, pending-operation and event-ingestion contract assertions failed
  against the prior contract, then passed after generation/implementation.
- Save ordering, uncertain start response, original snapshot reuse, concurrency,
  rollback, required plan linkage and pre-collection listing are covered.
- Reviewer findings for repository-ID filtering, optimistic UI identity, provider
  execution identity, recorded business outcome fallback and nonterminal CLI
  polling were reproduced and fixed with regressions.
- Source diagnostics are preserved through capture/ingestion/reprocessing tests.
- Node dashboard suite: 73 tests passed, including application visit-state icons,
  scoped output, replay during streaming, reconnect and run switching.
- Isolated mock integration passed before the final agreed route/schema changes;
  final full verification results are recorded below. A pending-operation
  regression fixture was corrected from the protobuf enum label to the stored
  SDK encoding (Started); production mapping already used the SDK enum value.

## Scope decisions

- Use the existing checkout on a feature branch for native implementation;
  no parallel implementers or additional worktree.
- Keep supplied plan values distinct from the resolved run snapshot and timeout.
- Start remains synchronous; saved-but-not-started work needs explicit same-ID
  retry. Automatic startup recovery and plan editing remain future work.
- Database lists retain recorded-state semantics; current detail may be fresher.
  No per-row live engine fan-out or observation framework.
- SavedRun lives next to definition.Execution, avoiding a definition/execution
  import cycle; the shared Plan value lives in execution.
- Raw source diagnostics are opaque; normal app views do not depend on their
  provider-specific contents.

## Final checks

- scripts/ci-go.sh test: passed after correcting the stored-enum test fixture.
- scripts/ci-go.sh race: passed.
- scripts/ci-go.sh vet: passed.
- scripts/ci-integration.sh: passed all mock workflow, restart, replay, isolation,
  ingestion and report-publication checks (139.725 seconds).
- node --test internal/dashboard/*.test.mjs: 73 passed.
- git diff --check: passed.
- Contract generation was repeated without a generated-output change.

An additional reset-boundary regression proved that an existing engine execution
must not be recovered for a different saved plan. Starts now carry plan identity;
recovery/read/cancel validate it. Focused Go tests passed. Final checks after that correction also passed:

- go test ./... (including real isolated PostgreSQL tests).
- go test -race ./internal/api ./cmd/submit.
- go vet ./....
- scripts/ci-integration.sh: all checks passed in 139.592 seconds.
- Final API and negative-routing tests passed; formatting and diff checks clean.

The integration suite exercises the actual generated clients, worker restart,
process replacement, workflow replay, artifact publication and saved/live event
capture on disposable Compose resources. The Node app tests exercise navigation,
submission and replay against application-shaped fixtures; no separate manual
browser visual inspection was performed because this change adds no layout.


Deferred internal agent/Temporal separation is tracked on the Briquettes
Trollee backlog as issue 70988211-74a9-427f-80a8-40011d2111a3.
