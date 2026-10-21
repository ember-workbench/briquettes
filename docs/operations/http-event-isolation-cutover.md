# Move existing installations to HTTP content delivery

Keep the existing API artifact volume: it contains historical immutable objects
and must remain mounted at the API's configured `ARTIFACT_DIR`. Workers now own
separate persistent workspace volumes, including receipts and outboxes. The API
must never mount a worker's workspace or receipts. New installs can start with
the checked-in Compose definitions directly; no schema migration was added.

1. Stop producers (coder/reviewer activities and orchestrator dispatch), allow
   active work to settle or cancel with its existing recovery state intact, then
   stop workers and the API. Snapshot the database, old artifact volume and each
   workspace/outbox volume. Record service versions, worker IDs, invocation IDs,
   input digests, mount sources and checkpoint time in a cutover inventory. Keep
   these snapshots until validation and the deployment's retention period end.
2. Inventory legacy `<artifact-root>/<job>/receipts/<step>/<visit>.json` files.
   Read each saved `invocation.worker_id` and map it to that owning worker. Copy
   the job-relative receipt tree into that worker's private
   `WORKSPACE_ROOT/receipts/<worker-id>` root. Preserve exact bytes, permissions,
   invocation fields and input digests. If an explicit private `ARTIFACT_DIR` is
   used, copy to that configured root instead. Compare checksums and reject
   destination conflicts; do not overwrite a different completion. Retain
   accepted implementation receipts and lease/Git recovery state in their
   original private workspaces. If accepted report state already exists, retain
   its lease directory too.
3. Inventory every pending/quarantined outbox entry on each worker. Legacy entries
   are `.json` files; new entries are `.bundle/record.json` with `body.data`.
   For each legacy artifact reference, verify the old artifact manifest and data
   digest, media type and job scope in the API artifact root. If content lived on
   another old shared volume, copy its job-scoped `objects/<id>.json` and
   `objects/<id>.data` pair into API ownership, compare checksums, and reject any
   conflict. Keep the pending envelopes and their stable IDs unchanged. New
   bundles carry their own content; keep each entire bundle together. Never
   acknowledge or remove an envelope merely because an upload exists.
4. Re-run the inventories after copying. Every completion must exist under the
   owning worker's private root with matching invocation/input identity; every
   queued remote-only reference must resolve from API storage. Record copied
   paths/checksums in the inventory so an interrupted copy can resume by comparing
   rather than overwriting. Missing evidence or a conflict blocks cutover; restore
   the snapshot or reconcile ownership before proceeding.
5. Apply the new mounts/configuration. Keep `artifacts:/artifacts` on the API;
   remove it from coder/reviewer/GitHub/common definitions. Use distinct persistent
   workspace sources for coder and reviewer, and remove worker
   `ARTIFACT_DIR=/artifacts` overrides. Set paired `HISTORY_INGEST_URL` and
   `HISTORY_INGEST_TOKEN` for each agent worker, including Claude reports. Validate
   the rendered deployment configuration, then inspect runtime mount sources:
   API artifact storage and each worker recovery source must be different
   operating-system mounts, with no worker recovery mount on the API.
6. Start database/migrations/API, then workers and dispatch. Verify a previously
   downloaded artifact still downloads through
   `/jobs/{id}/artifacts/{artifact-id}`. Verify pending IDs become accessible at
   `/jobs/{id}/source-records/{record-id}` and drain only after source receipts.
   Recover a completed invocation from its unchanged receipt without a new model
   session; test accepted-report publication from private state. Check normalized
   events/usage and processing status after catch-up. Reprocessing uses originals
   and does not rerun the model. Keep snapshots and the old volume; this procedure
   never deletes them. Rollback requires restoring the matching stopped-service
   snapshot and mount configuration, not merging divergent live state.

API/worker restarts with their volumes retained are recoverable. Permanent loss
of a worker volume loses its unacknowledged outbox and private receipts; loss of
API artifact storage loses uploaded content even if PostgreSQL references remain.
Backups and bounded outbox capacity remain deployment responsibilities.

Container stdout/stderr emission is tested locally. Verify the deployed collector
ships both streams with correlation labels and can reconstruct base64 chunks;
check Grafana/Loki arrival and retention separately. Local tests do not establish
collector configuration or retention guarantees.
