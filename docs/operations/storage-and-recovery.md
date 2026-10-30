# API service storage and recovery

For a fresh deployment, use the checked-in Compose definitions or equivalent
isolated storage in the deployment platform. The checked-in SQL migrations are service schema lineage;
applied migrations remain immutable. Migration 000006 clears format-dependent plans, executions, events and projections; see the
[rollout instructions](../events.md) before
upgrading or restoring an older backup.

Migration 000007 adds another explicit reset of the application execution/event
tables. It preserves the publication counter, resets Temporal discovery and cannot
restore discarded rows on downgrade. The API requires version 7; applying it is an
explicit migration operation. It does not delete worker volumes or API artifact
files. Keep producers stopped and incompatible outboxes empty during the reset.

The system has three distinct persistence owners:

- `DATABASE_URL` selects the API service PostgreSQL database. Plans, executions, and
  events share this required database. API startup validates the service schema;
  `migrate` applies ordered service migrations explicitly. Current unqualified tables use `public`.
- `ARTIFACT_DIR` on the API contains immutable uploaded originals and reports.
  PostgreSQL stores references for bodies above 4 MiB. Keep database and artifact
  backups consistent so referenced bytes remain retrievable.
- Each worker owns a private persistent workspace volume. Its receipts default to
  `WORKSPACE_ROOT/receipts/{worker_id}` and its outbox to
  `WORKSPACE_ROOT/history-outbox/{worker_id}`. The API must not mount this volume.

Compose uses `api-db` and `api-data`, with application database/owner
`briquettes_api`. Kubernetes can supply the CNPG-generated application URI
from cluster `briquettes-api-cnpg` as `DATABASE_URL`. This selects a database,
not a new SQL schema. Database credentials belong to the API and migration job;
workers use `API_SERVICE_TOKEN` with the same shared credential value for
authenticated API requests instead.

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
`/api/executions/{id}/artifacts/{artifact-id}`, and resolving an original through
`/api/executions/{id}/source-records/{record-id}`. Test invocation recovery against matching
receipt identities and inputs. Do not infer hardware power-loss guarantees from
process restart tests.

Process stdout/stderr emission is tested locally. Verify deployed collection,
Grafana/Loki arrival, correlation labels and retention independently. Local tests
do not establish deployment log retention.

## API resource ownership

The API composition root opens one application pool and passes it to execution
and event repositories. Repositories own SQL and transaction boundaries and do
not close the pool. On shutdown, the API stops and joins event collection and
processing before closing their shared pool and clients. The explicit migration
and events-reprocess commands construct and close their own connections.
This package reorganization adds no schema migration or data reset.
