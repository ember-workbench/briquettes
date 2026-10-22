# API service database ownership

This records the database correction before the shared service authentication
follow-up below; earlier token requirements are superseded by that follow-up.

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

## Shared service authentication follow-up

The API reads `API_TOKEN`; outgoing clients read `API_SERVICE_TOKEN`, with the
same credential value and no alias or separate role. `api.Config.Token` and the
common HTTP boundary protect REST and A2A; history has no credential configuration.
Only GET/HEAD health, service info and agent-card discovery are public. Protected
requests fail closed with 503 when no token is configured, and 401 with a Bearer
challenge for missing/invalid credentials. A token without PostgreSQL supports
stateless authenticated operations. Database-only startup still checks the schema;
history starts only when the composition root has both a pool and service token.

The optional submit CLI and worker publisher read `API_SERVICE_TOKEN` for the
same credential. Compose maps its single `API_TOKEN` configured value into each
service's appropriate environment name. Submit
binds credentials to its configured origin and refuses redirects for REST/A2A.
Inherited environment filtering is not isolation against arbitrary worker-pod code.
Sender-name regressions for capture, submit and inherited environment filtering
failed before the loader changes and passed afterward. Configuration tests also
verify there is no fallback between the server and sender environment names.

Focused auth, startup, clients, workers, contracts and real PostgreSQL suites
passed; PostgreSQL completed in 28.901s. Reproducible generation, both Compose
configurations and whitespace checks passed.

Review found that kin-openapi's security validation buffered otherwise unused
GET/HEAD/cancel bodies. A permanent read-probe regression failed before the fix
and passed after removing duplicate schema authentication only from private
runtime validation copies. The authored/generated contract keeps its bearer
security requirements; the common HTTP boundary owns enforcement. Upload schema
validation still excludes its streaming body.

Two full Go runs reproduced PostgreSQL removal during the SSE test (unexpected
EOF, then connection refused and removal already in progress), including a run
without concurrent integration. A fresh controller probe using
`go test -p 1 -count=1 ./cmd/api ./internal/history/postgres -timeout 120s` passed
(2.479s / 27.601s). The packages share a Testcontainers reaper session. CI now
serializes package execution for ordinary/race phases with uncached tests; every
package, race check and vet remains enabled. No reaper was disabled.

Final `scripts/ci-go.sh` passed with server `API_TOKEN` and sender
`API_SERVICE_TOKEN`: ordinary PostgreSQL 27.831s / race 30.282s;
API startup 2.580s / race 3.131s. `go vet ./...` passed in the same controller.
Final `scripts/ci-integration.sh` passed with the same final environment wiring
in 134.211s. Actual database-only API startup passed in 1.50s; authenticated
REST/A2A workflow recovery passed in 123.72s; isolated-volume history and
child-process cleanup passed; accepted report recovery after worker replacement
passed in 6.18s. The suite completed its namespaced resource cleanup.

Independent review confirmed the shared auth boundary and the runtime-validator
fix, then separately confirmed server/sender environment naming and homelab
Secret references. No outstanding findings remain.
