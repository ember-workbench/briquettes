# API service database ownership

PostgreSQL belongs to the API service. `DATABASE_URL` is its only connection
setting; history receives the API-owned pool and keeps its domain repositories,
tables, transforms and queries. The API composition root owns pool creation and
closure. `internal/migrations` owns the service schema version and compatibility
check. Both the migration command and history reprocessing use `DATABASE_URL`.

Leaving both `DATABASE_URL` and `HISTORY_INGEST_TOKEN` unset preserves stateless startup. `DATABASE_URL` without an ingestion
token opens and validates the service database without starting history. An
ingestion token without a service database is rejected. Configured databases
always require current, clean migrations, even when history is disabled.

Development and CI Compose use `api-db`, `api-data`, and application database/owner
`briquettes_api`. Current SQL uses `public`; checked-in SQL migration files
are unchanged. There is no deployed legacy database or compatibility alias.
Current operational guidance is [storage ownership and recovery](../../operations/storage-and-recovery.md).

Focused verification passed:

- `go test ./cmd/api ./cmd/migrate ./cmd/history-reprocess ./internal/database ./internal/migrations ./internal/history/postgres ./tests/integration`
- Fresh real PostgreSQL startup regression with `DATABASE_URL` and no history
  token: absent migrations and dirty schema rejected; current migrations accepted;
  `public` retained; history setup failure leaves the service-owned pool usable.
- Canonical configuration/stateless/token requirements, component shutdown,
  service version checks and existing migration/data-preservation regressions.
- `go generate ./api` leaves generated output unchanged; development and CI
  `docker compose config --quiet` pass; `git diff --check` passes.

Full verification at code/test commit `c55b151` passed:

- `scripts/ci-go.sh`: all Go/PostgreSQL tests, race suites and vet passed on a
  fresh full run. PostgreSQL package: 28.262s ordinary / 30.482s race; API package:
  2.758s ordinary / 3.603s race.
- `scripts/ci-integration.sh`: passed in 140.727s. The actual API service was
  force-recreated with its valid `DATABASE_URL` and an empty ingestion token;
  health succeeded and history returned 503 (disabled). Normal configuration
  was restored before the remaining cases. This startup case passed in 1.15s.
- Existing factory recovery/replay, container replacement, distinct storage
  mounts, multi-megabyte original retrieval and actual worker report recovery
  also passed; report replacement recovery took 7.06s.
- Both Compose configurations, unchanged OpenAPI generation, formatting and
  clean-diff checks passed. No SQL migration files changed.

The initial full Go run failed during an SSE test after its PostgreSQL container
was removed: unexpected EOF, connection refused, then container cleanup reported
removal already in progress. A fresh complete run passed without code changes.
No test was skipped or treated as passing because of that failure. The existing
chmod regressions still explicitly skip under Docker UID 0, with their separate
unprivileged-host evidence recorded in the isolation verification.

These checks use the existing mock-provider CI stack and do not establish live
provider behavior, deployed log retention or Kubernetes deployment state.
