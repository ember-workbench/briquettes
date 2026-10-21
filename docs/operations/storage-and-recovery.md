# API service storage and recovery

This project has no deployed legacy database to migrate. Start fresh deployments
with the checked-in Compose definitions or the equivalent isolated storage in the
deployment platform. The checked-in SQL migrations are service schema lineage;
their filenames and history tables remain unchanged.

The API owns three distinct persistence responsibilities:

- `DATABASE_URL` selects the API service PostgreSQL database. History is one
  consumer. API startup validates the service schema; `migrate` applies ordered
  service migrations explicitly. Current unqualified tables use `public`.
- `ARTIFACT_DIR` on the API contains immutable uploaded originals and reports.
  PostgreSQL stores references for bodies above 4 MiB. Keep database and artifact
  backups consistent so referenced bytes remain retrievable.
- Each worker has a private persistent workspace volume. Its receipts default to
  `WORKSPACE_ROOT/receipts/{worker_id}` and its outbox to
  `WORKSPACE_ROOT/history-outbox/{worker_id}`. The API must not mount this volume.

Compose uses `api-db` and `api-data`, with application database/owner
`briquettes_api`. Kubernetes can supply the CNPG-generated application URI
from cluster `briquettes-api-cnpg` as `DATABASE_URL`. This selects a database,
not a new SQL schema. Database credentials belong to the API and migration job;
workers use the internal HTTP ingestion credential instead.

An outbox entry remains pending until an exact source-record receipt, including
when upload responses are lost. Keep complete `.bundle` directories and their
`record.json`/`body.data` together when restoring worker state. Rejected or corrupt
originals remain attributable in quarantine. Acknowledged cleanup can be retried
without blocking healthy delivery; retained cleanup bytes still count toward the
outbox quota.

Accepted reports remain under the owning lease's `accepted-reports` directory
until publication and the completion receipt are durable. Retain the entire
private workspace when replacing a worker. Restarts and worker replacement with
volumes retained recover delivery without a second model invocation. Permanent
worker-volume loss loses unacknowledged originals and private receipts; permanent
API artifact-volume loss loses content even if database references remain.

Validate backups by restoring into an isolated environment, applying any pending
service migrations, downloading a report through
`/jobs/{id}/artifacts/{artifact-id}`, and resolving an original through
`/jobs/{id}/source-records/{record-id}`. Test invocation recovery against matching
receipt identities and inputs. Do not infer hardware power-loss guarantees from
process restart tests.

Process stdout/stderr emission is tested locally. Verify deployed collection,
Grafana/Loki arrival, correlation labels and retention independently. Local tests
do not establish deployment log retention.
