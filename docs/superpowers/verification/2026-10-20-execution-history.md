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
