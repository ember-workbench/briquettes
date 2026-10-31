# API service storage and recovery

Run the `migrate` command with `DATABASE_URL` before starting the API. Compose
runs this as a separate service. API startup validates the database schema and
does not apply migrations.

The system has three distinct persistence owners:

- `DATABASE_URL` selects the API service PostgreSQL database. Plans, executions,
persisted visits, attempts, sessions and events share this required database.
Their application keys and relationships outlive upstream Temporal history.
Tables use PostgreSQL's `public` schema.
- `ARTIFACT_DIR` on the API contains immutable uploaded originals and reports.
PostgreSQL stores references for bodies above 4 MiB. Keep database and artifact
backups consistent so referenced bytes remain retrievable.
- Each worker owns a private persistent workspace volume. Its receipts default to
`WORKSPACE_ROOT/receipts/{worker_id}` and its outbox to
`WORKSPACE_ROOT/history-outbox/{worker_id}`. The API must not mount this volume.

Compose uses `api-db` and `api-data`, with application database/owner
`briquettes_api`. Kubernetes can supply the CNPG-generated application URI
from cluster `briquettes-api-cnpg` as `DATABASE_URL`. This selects a
database, not a new SQL schema. Database credentials belong to the API and
migration job; workers use `API_SERVICE_TOKEN` with the same shared credential
value for authenticated API requests instead.

An outbox entry remains pending until an exact source-record receipt, including
when upload responses are lost. Keep complete `.bundle` directories and their
`record.json`/`body.data` together when restoring worker state. Rejected or
corrupt originals remain attributable in quarantine. Acknowledged cleanup can be
retried without blocking healthy delivery; retained cleanup bytes still count
toward the outbox quota.

Workspaces are grouped by `(execution_id, group, name)` at
`WORKSPACE_ROOT/executions/<execution>/<group>/workspaces/<name>/workspace`. The
worker's `workspace_group` is a storage grouping, not an agent role or a
permission boundary. Different steps and visits can share the same directory.
Keep its identity marker, checkout and adjacent metadata together. A new named
directory is independent; explicit preparation can refresh it. A retry preserves
later edits and never silently rebuilds missing established state.

Accepted reports remain in the owning workspace's `accepted-reports` directory
until publication and completion receipts are durable. Native resume homes and
exact session IDs remain outside the checkout, separated by configured step.
Conversation identity is stored beside its native directory, so deleting that
directory cannot make a retry look like first use. Later visits require
established identity rather than initializing a new conversation. Fresh-mode
homes are deleted after invocation. Missing or incompatible retained history
fails explicitly. Unfinished work retries the same instructions against
preserved files; existing accepted-answer receipts skip another native call.

A Temporal session pins all workspace steps for one configured worker/execution
to the selected process. Session completion does not delete files. Process death
or session expiry fails that execution; keeping its disk does not transparently
resume the lost session or move work to another replica. There is no automatic
cross-worker restore. Retain state for diagnosis and explicit future recovery.

Worker outbox delivery can recover after process replacement when its private
volume is retained. That delivery recovery is independent of workflow-session
survival. Likewise, immutable receipts can recover an exact activity result when
executed with the same identity/inputs; they do not resurrect a failed workflow.
Permanent worker-volume loss loses unacknowledged originals and private state;
permanent API artifact-volume loss loses content despite database references.

This is a clean configuration/interpreter cutover for new executions. Deploy the
API, orchestrator, workers and configuration together. Do not resume
old-contract histories on the changed interpreter. The application does not
terminate old runs, reset databases or delete histories as part of this feature.

Validate backups by restoring into an isolated environment, applying any pending
service migrations, downloading a report through
`/api/executions/{id}/artifacts/{artifact-id}`, and resolving an original
through `/api/executions/{id}/source-records/{record-id}` for an agent/worker
record. Temporal originals remain internal. Test invocation recovery against
matching receipt identities and inputs. Do not infer hardware power-loss
guarantees from process restart tests.

Process stdout/stderr emission is tested locally. Verify deployed collection,
Grafana/Loki arrival, correlation labels and retention independently. Local
tests do not establish deployment log retention.
