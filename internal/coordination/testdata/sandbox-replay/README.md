# Sandbox lifecycle replay baseline

Captured before runtime edits at repository revision
`4c17bbc04bff0825ac6d14012c16cc238b8c1f09` on 2026-12-07.
Production code is identical to base `65dde216cae91128a1b715be79af19cd74cbc928`.

Official CLI: [Temporal v1.10.0](https://github.com/temporalio/cli/releases/tag/v1.10.0),
reporting Server 1.32.2. Downloaded linux/amd64 archive from that release over
HTTPS; SHA-256 matched its official `checksums.txt`:
`521f461f3d108902763bb71e85cd0fd382dc9357b59604ae03da6ae734d16890`.
SDK v1.49.0; Go 1.27.3. Disposable in-memory server bound to 127.0.0.1 with
version checking disabled, fake activities only, no credentials or external
provider calls. Worker and server were stopped after capture.

`TestCaptureSandboxReplayHistories` exercises production WorkItemWorkflow and
existing updates/queries. A channel holds the creation activity until closure or
external cancellation is visible, then lets the late successful identity settle.
The other cases exercise successful preparation/completion and permanent
creation failure followed by completion without a cleanup identity. Assertions
verify intermediate status, exact public failures, deletion and suppressed
clone/notice calls. Histories came from GetWorkflowHistory after terminal outcome;
they are not synthesized. All four replayed successfully against the baseline.

Sanitization replaces only history `identity` fields with `baseline-test-worker`
and formats JSON. Payloads contain only existing fake test identities/repository
and fake runtime/clone/notice values. Event IDs, timestamps, run IDs, arguments,
results, memo, SDK flags, activity options and command order are unchanged.
Sanitized histories also replayed against baseline before extraction.

| Fixture | Events | SHA-256 |
| --- | ---: | --- |
| prepared-completed.json | 43 | ce41b78a1dc1a5428efe27410d6ecd82edc1c5baca6e0239bd1d5328a128c977 |
| late-creation-completed.json | 25 | 88633e8cd82df898be1edc294c55191342c20b3a0256c0a54dffb2668d9cb864 |
| preparation-failed.json | 25 | 9a426d3843c94853f33b126436f9e30fdfe9feeccc92c814044c829990fc25c9 |
| canceled-inflight.json | 32 | 10690befc8a1878aee603a2005f3292ad12625dbef24cd14cc0b804931d2717c |

Default `TestWorkItemSandboxReplay` reads only these local fixtures and uses the
SDK replayer. It starts no service and needs no CLI.

To capture new histories deliberately, check out the recorded baseline and apply
the capture test only, then supply an already-provisioned CLI and a separate
output directory:

```sh
RUN_SANDBOX_HISTORY_CAPTURE=1 TEMPORAL_CLI=/tmp/temporal \
  SANDBOX_HISTORY_DIR=/tmp/sandbox-histories \
  go test ./internal/coordination -run '^TestCaptureSandboxReplayHistories$' -count=1 -v
```

Do not overwrite these baseline histories with post-refactor output.
Replay covers these recorded decisions; it does not prove all possible histories
or live provider/process behavior. Workflow characterization tests cover the
broader failure/timing/exceptional-state matrix.
