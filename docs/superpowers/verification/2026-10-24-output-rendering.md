# Output rendering verification

Implemented frame-batched application paints, keyed output reconciliation, and a 240 ms eased live-output follower. Full replay and server-side filtering remain unchanged.

## Checks

- `node --test internal/dashboard/*.test.mjs`: 38 passed.
- `go test -p 1 ./...`: passed with Go-cache/Docker access outside the filesystem sandbox, matching CI package serialization. A concurrent run lost its shared PostgreSQL container during `TestLiveHistoryHandoffReconnectMultipleWatchersAndHeartbeat` and `TestSlowHistoryReaderDisconnectsWithoutBlockingCapture`; both passed in the serial run.
- `go test -count=1 ./internal/dashboard`: passed after final embedded JavaScript changes.
- `git diff --check`: passed.
- Temporary headless Chrome harness using actual dashboard markup, stylesheet, renderer and scroll follower: PASS. Checked first positioning at latest, unchanged node identity, expanded details, no immediate live-update jump, programmatic scroll events retaining follow intent, reaching latest, pausing at top and resuming latest.

## Diagnostic comparison

A temporary Node harness replayed the same 2,000 synthetic command events through the original and updated renderer using the same lightweight DOM boundary. Values are local diagnostic measurements, excluding browser layout/network/database work.

| Renderer / scheduling | Elapsed | Created element objects |
| --- | ---: | ---: |
| Original, paint each event | 2,675 ms | 14,015,001 |
| Original, paint every 100 events | 36 ms | 147,081 |
| Incremental, paint each event | 1,174 ms | 22,001 |
| Incremental, paint every 100 events | 18 ms | 14,081 |

Production batches at animation-frame boundaries, not at a fixed event count. Node identity/behavior tests and the app's 100-event burst test protect the optimization without asserting machine-dependent timing.

## Review

Independent review identified continuous-target animation starvation and missing viewport resize observation. Both were reproduced with failing tests and corrected. A further regression test covers stale animation timestamps between separate bursts. No outstanding review findings.
