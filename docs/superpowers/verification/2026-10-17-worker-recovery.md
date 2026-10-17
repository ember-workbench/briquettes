# Real coder worker recovery verification

The user authorized a controlled worker restart/recovery test after the successful
[PR workflow smoke](2026-10-17-pr-smoke.md). No application or deployment behavior
was changed for the test.

## Workload and interruption

- Job: `recovery-smoke-20261017-1`, workflow `software-change`.
- Temporal run: `01a14b6d-0b57-725e-97f0-fd39cbf73dd2`, namespace `briquettes`.
- Frozen execution digest: `5eca8ab5b3a6726bc4ec425a300cb31510d3cb3503ec6760fb1ccc1168645e4f`.
- Demo base: `main` at `2893344ba682c2c1b493468e1e4e044b750f12c3`.
- Branch: `factory/recovery-smoke-20261017-1`.

The task allowed changes only to `RUNNING.md`. It instructed the first invocation
to write a short checkpoint and pause for 120 seconds. A recovered invocation was
to preserve the checkpoint, pause briefly for observation, then finish the guide
and verify `go run main.go`. The final target was a small documentation change;
no code, workflow, or other documentation changes were authorized.

Before interruption, Temporal described `ImplementV1`, activity ID
`implement/1/1`, as Started on attempt 1. `RUNNING.md` was uncommitted and contained:

```markdown
# Running the demo

<!-- recovery-smoke-20261017-1 checkpoint -->
```

Its SHA-256 was
`f08ab94daceb47009b4744b2250c6a96dd58e065eaae694cc29f29a40be730fe`.

The test deleted the exact active coder pod normally with
`kubectl delete pod ... --wait=true --timeout=150s`. The pod's configured
termination grace period remained in effect; no force deletion, grace-period
reduction, deployment edit, or PVC deletion occurred.

| Identity | Before | After |
| --- | --- | --- |
| Pod | `briquettes-worker-coder-5b9fb7b6d-tz7hq` | `briquettes-worker-coder-5b9fb7b6d-9fgzd` |
| Pod UID | `e32ad390-dc6a-41fc-943a-b90449b03103` | `c30016fc-3ff6-4ce5-a9b4-278078a6b1e8` |
| Node | `talos-7t6-944` | `talos-eeh-jcr` |
| Invocation directory | `.invoke-implement-1-4239826397` | `.invoke-implement-1-3997399029` |
| Codex session | `01a14b6d-1043-79b2-86e1-3970d9509b76` | `01a14b6e-0258-74d0-9b53-cf32c1dc1eee` |

## Preserved workspace and retry

Both attempts used the same persistent workspace:
`/workspaces/jobs/recovery-smoke-20261017-1/coder/workspace`.
The coder PVC retained UID `8ac669a7-de48-41ee-9407-5f35c1bd8216`, volume
`pvc-8ac669a7-de48-41ee-9407-5f35c1bd8216`, and Bound status while moving nodes.

On the replacement pod, before completion, the checkpoint still had the identical
SHA-256 above and remained uncommitted. Two distinct invocation directories and
Codex session IDs confirmed a fresh agent session with the retained working files.
Only session identifiers were read; session configuration and credential contents
were not inspected.

Temporal described the same activity ID and visit as attempt 2, Started on the
replacement worker, with last failure `activity Heartbeat timeout`. Persisted
history subsequently recorded attempt 2 completing. Preparation was not rerun;
push and PR creation each executed on attempt 1 after recovery.

## Published candidate

The recovered implementation produced exactly one commit beyond its base:
`0f6d26e68330cf947ac8600a5d3f93c187dffc71`, message
`docs: add concise Go demo running guide`.

previous pull request contained
only `RUNNING.md` (17 additions), preserved the checkpoint comment, and remained
open/unmerged. The published SHA matched coder workspace HEAD. Read-only Git
status with optional index locking disabled reported no uncommitted/nonignored
files.

[CI run 39064524591](https://github.com/example-org/project-20/actions/runs/39064524591)
passed with event `pull_request` and head SHA equal to this exact candidate.

## Final result and scope

The terminal API state was `completed`, outcome `approved`, with all six graph
steps on visit 1. Persisted Temporal history was Completed with no pending
activities: implementation completed on attempt 2; preparation, push, PR creation,
and review each ran on attempt 1. CI inspection used three ordinary polls within
one visit. The result returned the PR URL. The reviewer approved the file scope,
checkpoint preservation, run command/output, and exact-candidate CI result.

The timing/restart evidence comes from direct operator observations, file hashes,
worker identities, session identifiers, and Temporal history, not the reviewer’s
interpretation of the final document. The reviewer correctly noted that pause
timing cannot be established from a candidate diff alone.

This verifies normal pod replacement during active uncommitted coding, across
nodes, with persistent partial files, a fresh agent session, bounded activity
retry, a clean committed candidate, and no duplicate commit or PR. It does not
simulate force deletion, storage loss, overlapping stale writers, or interruption
during commit/push/PR side effects. No additional failure was injected and the
resulting PR was not merged. Temporary API and Temporal port-forwards were closed
after verification. No secret store or credential values were accessed.

## Documentation follow-up

The same commit adds [How briquettes works](../../how-it-works.md), with
component, workflow, and recovery diagrams, and explanatory Go comments around
contracts, ownership, and retry reconciliation. This does not change application
behavior or repeat the live test.

Validation after the documentation changes:

- `go test ./... -timeout 90s` and `go vet ./...` passed.
- Go scanner comparison against the previous commit confirmed unchanged code
  tokens in all 39 edited Go files; the changes are comments and formatting.
- All three Mermaid diagrams passed Mermaid 11 syntax parsing, and the guide's
  30 local Markdown links resolved.
- `gofmt` and `git diff --check` were clean.
- Independent source review found a CI identity wording issue, corrected to
  distinguish check runs grouped by app/suite/name from statuses grouped by context.
