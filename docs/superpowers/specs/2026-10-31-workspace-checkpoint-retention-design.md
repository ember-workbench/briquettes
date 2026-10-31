# One evolving workspace per execution

## Agreed behavior

An execution uses one evolving workspace per workspace group, containing its
checkouts, partial edits, native conversations, session IDs, receipts and other
existing execution state. Workers run steps; the manager retains the latest
complete saved state.

- Save after business success or terminal business failure.
- Rsync a replacement using current saved files as the basis. Publish only after
  collection and worker-generation validation succeed.
- Keep the previous complete state until publication, then retire it. Business
  failure does not prevent advancement of successfully saved state.
- Retry the failed step with the latest saved files and conversations. No
  rollback to the last successful business step.
- Keep the latest saved workspace directory regardless of how the execution
  ends: success, failure, or cancellation. Do not add a final cleanup activity.
- A separate future scheduled retention job may remove old execution directories.
  Its schedule, eligibility and retry policy are outside this feature.
- Old-version retirement failures warn without failing business work. Database
  history and published API artifacts retain their independent lifetime.

## Approaches

1. Per-step checkpoints retired only after business success: superseded; this
   introduced rollback semantics that are not wanted.
2. Rsync over the sole saved directory: retryable while the source survives, but
   worker loss mid-transfer can leave mixed old/new state.
3. Rsync a replacement using current as its basis, publish, then retire: selected.
   One logical workspace with temporary physical overlap; no separate per-step
   deletion activity.

## Implementation direction

Keep existing CopyRef generation identities for Save idempotency, not historical
restore promises. Each manager execution/group has a current.json manifest
pointing to its published generation. Flatten payload paths to copies/<save-id>,
where save-id is the SHA-256 of CopyRef; keep run/step/visit in metadata. Setup restores current state, including
partial work collected after failure. A supplied Source is validated for identity
but no longer selects historical files. Expected established state must not be
silently replaced with an empty workspace.

Save uses sibling staging and rsync --link-dest against the immutable current
generation. Never use --inplace or mutate published hard-linked files/metadata.
Finalize the replacement and atomically replace the manifest on the same
filesystem. A retry of an already-published Save returns its recorded identity
before contacting a possibly cleaned/unavailable worker. A stale older Save
must not rewind current. Physical transfer targets are excluded from logical
Save identity so a replacement worker can acknowledge the same completed save;
invocation, result and failure status remain checked. Retirement preserves an
unpublished successor still based on current, including during a duplicate
current-Save attempt. Small per-Save receipts remain after payload retirement
to distinguish stale requests from new work. Retirement stays inside the manager; removal failure
warns without invalidating publication. Serialize manager filesystem operations
with its root-level state lock, outside execution directories.

Do not add workflow activities, completion helpers or terminal-state cleanup
branches. The orchestrator and workspaceflow retain their existing interfaces
and scheduling. Worker cleanup remains the existing per-step activity; it is
separate from retention of manager-owned saved state.

## Evidence safety

Transfer the existing pending/quarantined capture state with the workspace;
replacement must not lose the only undelivered copy. Keep the current outbox
and acknowledgement behavior unchanged. The separate flush ticket fixes the
capture completion boundary; this feature does not depend on a final deletion
barrier. The future retention feature must address evidence safety before
deleting execution directories.

## Boundaries and proposed operational choices

- No compression, plugin exclusions, custom chunk store, TTL/sweeper, separate
  conversation persistence or historical rewind support.
- No cleanup based on terminal outcome and no new workflow activity or cleanup
  timeout. Retained storage grows with executions until the future retention
  feature is implemented, rather than with every saved step.
- Coordinated drain/cutover for new executions: changing manager restore
  semantics is not made compatible with old histories by a version marker alone.
  No automatic migration or production cleanup is part of planning.

## Verification

Prove shared unchanged files, safe interrupted publication, manager/worker loss
recovery, idempotent Save after lost replies, continuation of failed-step files
and conversations on another worker, and one current generation after retirement.
Prove the current workspace remains after success, failure and cancellation;
other executions/groups and captured evidence survive replacement; retirement
errors do not invalidate Save; and no final cleanup activity is scheduled.
