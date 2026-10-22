# Execution history verification

Implemented in the existing checkout on `feat/execution-history`. The API now
owns PostgreSQL history, authenticated ingestion, original source retrieval,
normalized projections, Temporal collection, cursor queries and SSE. Codex and
mock workers capture context and streams through a durable local outbox; the
existing artifact volume holds large originals. Operational instructions are in
[execution history](../../execution-history.md).

## Verification

- `go test ./... -count=1 -timeout 120s`: passed, including real PostgreSQL 17
  Testcontainers tests for installation, existing-data migration upgrades,
  idempotent ingestion, publication ordering, projections and collector state.
- `go test -race ./internal/... ./pkg/... ./cmd/... -count=1 -timeout 120s`:
  passed on the full rerun, including the Git cancellation test.
- `go test -race ./internal/capture -count=1 -timeout 120s`: passed, including
  simultaneous sessions sharing one outbox and log mirror while retaining
  independent session identities and monotonically increasing sequences.
- `go vet ./...`: passed.
- `go generate ./api` followed by
  `git diff --exit-code -- api pkg/factoryapi`: passed; generation is reproducible.
- `gofmt -l api cmd internal pkg tests/integration`: no output.
- `git diff --check`: passed.
- `docker compose config --quiet` and the mock overlay: passed.
- `FACTORY_IMAGE=local/check FACTORY_TEST_IMAGE=local/controller
  COMPOSE_PROJECT_NAME=midnight-validation docker compose -f
  tests/ci/compose.yaml config --quiet`: passed.
- `TEST_NAMESPACE=history-final-2 scripts/ci-integration.sh`: passed all three
  tests. The factory recovery probe took 128.88 seconds; the container child
  cleanup probe took 1.61 seconds. The script built runtime/controller images,
  applied explicit migrations and cleaned its own stack, volumes and images.

The end-to-end probe exercises a real Temporal server, PostgreSQL, API and worker
containers. It stops the API while a later agent session starts, observes durable
queued originals, restarts the API and verifies their eventual retrieval. It
also verifies accepted repository/snapshot data, separate retry attempts,
accepted sessions with explicit unknown mock usage, typed Git/PR/CI observations,
SSE replay after a committed cursor, complete container-log emissions, workflow
replay and preservation of accepted agent work across worker replacement.

The first end-to-end attempt exposed a test-client error: an explicitly empty
cursor emitted `?cursor=` and correctly failed OpenAPI validation. The probe now
starts at the valid cursor `0`; the full rerun passed. An earlier race run hit
an existing Git helper's two-second startup timeout during concurrent image
building. Its standalone cancellation regression passed without changing the
production code or test limit.

## Rollout limits

The full pipeline uses mock model/GitHub boundaries and pinned Codex protocol
fixtures; no live model session or external GitHub mutation was performed.
Container emissions were verified, but arrival in the deployed Loki instance,
scraper labels, retention and backup policies require deployment verification.
Tempo/OTLP infrastructure and the management UI remain separate work. No push,
publish or merge was performed.

## Implementation rulings

These record the implementation decisions made while carrying out the approved
plan, in order, with their practical limits.

1. Split the initial schema and indexes into separate ordered migrations to test
   upgrades with existing data; migration SQL is embedded in the explicit
   command. Zero steps applies pending migrations, negative steps rolls back.
   Cancellation cleanup uses bounded connection, lock and statement timeouts.
   Cost if unsuitable: changing the command interface or adding another forward
   migration; applied migrations remain immutable.
2. Normalized payloads above 64KiB reference the unchanged source; semantic
   parsing above 16MiB is unsupported while original bytes remain downloadable.
   Session reduction follows source sequence, replaces usage by scope and keeps
   previously selected interpretations when a reprocessing attempt fails. Reads
   use one repeatable-read snapshot. Cost: large/unsupported records require
   original retrieval, and failed replacements retain the earlier interpretation
   alongside the processing diagnostic.
3. Added envelope version 1 separately from provider and schema versions, plus
   event generation/version/source sequence. Scalar metadata is limited to 512
   bytes to bound query memory. API history starts only with database and token
   configuration, checks schema and joins background work before pool closure.
   Cost: producers must honor the envelope and metadata limits; history endpoints
   are disabled when configuration is absent.
4. The image exports its installed Codex version; custom images must identify
   their actual protocol version. Missing/unsupported versions preserve raw
   evidence without claiming compatible semantic transforms. Cost: a wrong
   custom version can select an incompatible parser; originals remain intact.
5. Mirror raw output once and reference its byte offsets from semantic records.
   Large context and final answers still reach logs when artifact writes fail.
   Disk exhaustion marks capture incomplete and recovered writes report observed
   gaps; cancellation does not skip finalization. Cost: reconstruction needs the
   correlated raw log parts, and finite storage cannot recover bytes lost during
   an outage that exhausts both available storage paths.
6. Preserve deterministic native Temporal event serialization, including unknown
   Protobuf fields, within the JSON/base64 application envelope. Support native
   JSON and Protobuf history batches without another application transport.
   Cost: interpreting those originals requires compatible provider tooling;
   application clients still receive JSON normalized events.
7. Added migration 3 for monotonic scheduler projection positions so reprocessing
   old lifecycle events cannot regress state. Collection completeness and pending
   snapshots remain independently updated. Visibility scans include executions
   closed since enablement; RPCs share sixteen permits and a 32MiB response bound.
   Cost: larger provider responses need operational attention, and recovery still
   depends on provider retention.

## Independent review and fixes

One fresh, read-only whole-branch review covered `3bb5aba..4954e4a` against the
specification, plan, coding conventions and implementation rulings. It found four
Important issues, no Critical issues and no deferred Minor issues. All four
entered one regression-driven fix pass:

- `TestSlowCaptureDoesNotFailSuccessfulProcess` first reproduced
  `exec.ErrWaitDelay` after a successful model process when output observation
  took 1.5 seconds. Observed streams now own their pipes and drain goroutines;
  process-group termination precedes joining capture, so output latency cannot
  change process success. Harness race tests passed.
- `TestWorkerShutdownJoinsActiveCaptureBeforeOutboxClose` exercises shutdown
  while a real captured session is waiting to finalize. The new worker activity
  owner cancels active contexts, stops the SDK and joins cleanup before sender,
  outbox and connection closure. Late activities are rejected. The test first
  failed because this ownership mechanism did not exist; worker race tests
  passed after implementation.
- `TestReprocessingRemovesUsageFromSessionSummary` first demonstrated stale
  totals after both a non-summary replacement and an empty replacement. Successful
  reprocessing now rebuilds the session even when replacement events no longer
  affect its summary. PostgreSQL regression tests passed.
- `TestWorkerObservedRetriesReconcileWithFinalSchedulerAttempt` first found only
  the final scheduler attempt. Worker session starts now project attempt identity
  with `worker_observed: true` and unknown activity state. Persistence preserves
  scheduler state/details regardless of arrival order. Process outcomes and
  acceptance remain separate session facts. Both arrival-order regressions
  passed against PostgreSQL; the added wire field was defined in OpenAPI before
  code generation and mapping.

The review set aside five explicitly bounded areas; these rulings retain them
without silently broadening the release:

1. Actual Loki/Tempo delivery remains deployment work. Cost: deployed arrival,
   labels and tracing are unverified despite tested container emissions.
2. Live provider behavior beyond pinned fixtures remains unverified. Cost: a
   deployed live-model smoke test is still needed.
3. Background collection/processing has one API owner. Cost: multiple API replicas
   require coordination before running their background loops concurrently.
4. Claude capture, UI/login and broker/parser replacement remain deferred by the
   user. Cost: future iterations must provide those capabilities separately.
5. Durable-volume loss remains outside delivery guarantees. Cost: destroyed
   originals require externally managed backups for recovery.

After the fix pass, `go test -race ./internal/... ./pkg/... ./cmd/... -count=1
-timeout 120s` passed all 22 tested packages, followed by `go test ./... -count=1
-timeout 120s` passing all 23 tested packages. `go vet ./...`, formatting and
`git diff --check` also passed on the corrected implementation. No second review
was dispatched; the regression tests and full suites verify the single fix pass.

`TEST_NAMESPACE=history-review-fixed scripts/ci-integration.sh` also passed all
three integration tests after the fixes, including the new assertion that every
captured session has a worker-observed attempt summary. Its owned resources were
cleaned successfully.

## CI toolchain alignment

The first PR run failed its generation check before tests ran: CI selected Go
1.26.0 from `go.mod`, while local generation used Go 1.27.1. Only the embedded
OpenAPI DEFLATE bytes changed. Decompressing the committed and CI values produced
identical 25,027-byte JSON schemas (SHA256
`b559692a3c4c387c1a1e1320df055d8684496a47034b1c93598d7e9d4df9e938`).
Running oapi-codegen v2.8.0 under Go 1.26.0 reproduced CI's compressed bytes.

Per the user's preference, the module/workspace Go version and both container
build images now use Go 1.27.1. Actions already reads `go.mod`, so it selects the
same version. Generation under Go 1.27.1 leaves the checked-in contract/client
unchanged; the generator dependency remains pinned.
