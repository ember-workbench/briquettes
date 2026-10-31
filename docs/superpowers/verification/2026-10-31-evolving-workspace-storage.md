# Evolving workspace storage verification

Branch: `feat/evolving-workspace-storage`.

The manager retains one current complete payload per execution/group. Saves use
rsync staging with an immutable hard-link basis, publish current atomically, and
retire superseded payloads. All execution end states retain saved state. No new
workflow activity, final deletion, compression or plugin exclusion was added.

## Validation

- `scripts/ci-go.sh`: exit 0; full unit suite, race checks and vet.
- `scripts/ci-integration.sh`: exit 0; isolated Temporal/PostgreSQL/SSH suite,
  319.406 seconds of integration tests.
- `git diff --check`: clean before committing.
- Real replacement test: 2 MiB unchanged file shares its inode, the changed file
  does not; rsync reports fewer transferred file bytes than the unchanged fixture.
  One finalized payload remains after replacement.
- Failed-step edits, receipts, native conversation identity and pending evidence
  restore on another worker from manager current, even with an older Source.
- Manager restart/publication tests verify old state survives incomplete
  replacement; a completed Save retries after worker Cleanup without recollection.
- Cancellation and worker-loss session proofs pass; normal completion retains
  manager state. Historical-copy assertions and unused fixture branches removed.

## Independent review

One read-only whole-branch review identified two Important retry interleavings.
Both were reproduced with failing tests and fixed; no Critical or Minor findings.

1. Retrying current Save could remove a ready unpublished replacement. Retirement
   now preserves a successor based on current. Staging and finalized forms both
   passed `TestCurrentSaveRetryPreservesReadyReplacement` after failing first.
2. A completed Save could reject a replacement worker after a lost response.
   Physical transfer Target is excluded from logical input identity; invocation,
   result and failure status remain checked. The focused regression failed first
   and passed after the fix. Production session regression
   `TestPublishedSaveLostReplySurvivesSessionReplacement` publishes, loses the
   reply, kills the original worker, then acknowledges from another worker
   without overwriting saved contents; it passed in the isolated stack (10.32s).

## Rulings and limits

- Work stayed in the requested repository on a new feature branch, rather than
  a worktree. Cost: no filesystem isolation from concurrent local edits.
- Small per-Save receipts remain after payload retirement to fence stale retries.
  Cost: metadata grows per Save until future whole-execution retention.
- Manager state stays uncompressed to support direct incremental rsync reuse.
  Cost: archive compression savings deferred; optional zip/export is future work.
- Payloads use flat `copies/<SHA-256-of-CopyRef>` paths. Cost: old layouts require
  the documented drain/cutover; there is no automatic migration.
- Incomplete Saves may adopt changed worker/result inputs on the same current
  basis, allowing session recovery. Cost: attempts are replaceable until collection
  is complete; published data and logical completed inputs remain immutable.
- Transfer Target is ephemeral, not logical Save identity. Cost: a replacement
  worker can acknowledge an existing save, while changed invocation/result/failure
  inputs still fail rather than overwrite its bytes.
- Hardware power-loss durability is not established by process-restart tests.
  Storage-level durability guarantees remain an operator responsibility.
- Retention, exports and plugin-cache management stay separate. Cost: completed
  execution directories and native caches remain until future retention work.
- Production deployment/fencing was not tested or changed. Drain existing
  executions and coordinate the storage cutover; mixed old/new histories are
  unsupported. No production files were deleted.
- Reviewer did not judge final CI status while it was running; the executor
  subsequently checked both full-suite exit statuses after the fixes.

The existing capture flush issue remains separate. No periodic retention job or
workspace archive endpoint is included.
