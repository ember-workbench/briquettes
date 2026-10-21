# API service database ownership

PostgreSQL belongs to the API service. `DATABASE_URL` is its only connection
setting; history receives the API-owned pool and keeps its domain repositories,
tables, transforms and queries. The API composition root owns pool creation and
closure. `internal/migrations` owns the service schema version and compatibility
check. Both the migration command and history reprocessing use `DATABASE_URL`.

No database/token preserves stateless startup. `DATABASE_URL` without an ingestion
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

Full Docker verification is recorded below after running the repository scripts.
