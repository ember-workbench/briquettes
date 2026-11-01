# Storage and recovery

For the execution overview, see [architecture](../how-it-works.md). This guide
covers deployment, durable state, failure recovery and backups.

## Database and durable stores

Run the `migrate` command with `DATABASE_URL` before starting the API. Compose
runs this as a separate service. API startup validates the database schema and
does not apply migrations.

The system separates application persistence from managed execution files:

- `DATABASE_URL` selects the API service PostgreSQL database. Plans, executions,
persisted visits, attempts, sessions and events share this required database.
Their application keys and relationships outlive upstream Temporal history.
Tables use PostgreSQL's `public` schema.
- `ARTIFACT_DIR` on the API contains immutable uploaded originals and reports.
PostgreSQL stores references for bodies above 4 MiB. Keep database and artifact
backups consistent so referenced bytes remain retrievable.
- The workspace manager retains one current saved workspace per execution/group
at `<manager-root>/executions/<execution>/<group>/copies/<save-id>`. The save ID
is a SHA-256 of the Save reference; run, step and visit identity stay in metadata.
`current.json` selects the complete published generation. `.staging/<save-id>`
is temporary collection state; `saves/<save-id>.json` contains small idempotency
receipts retained after old payloads are removed. Keep the manager volume when
replacing its process. The latest saved workspace remains after success, failure
or cancellation. Scheduled retention and workspace archive downloads are future
features; old executions are not removed automatically.
- Workers use private working storage at `WORKSPACE_ROOT`. Kubernetes workers use
`emptyDir`, without PVCs; Compose gives each worker its own working volume. The
API and other workers do not mount these directories. The manager accesses them
only through restricted SSH/rsync helpers.

Compose uses `api-db` and `api-data`, with application database/owner
`briquettes_api`. Kubernetes can supply the CNPG-generated application URI
from cluster `briquettes-api-cnpg` as `DATABASE_URL`. This selects a
database, not a new SQL schema. Database credentials belong to the API and
migration job; workers use `API_SERVICE_TOKEN` with the same shared credential
value for authenticated API requests instead.

`DATABASE_PASSWORD` sets the Compose development database password. The API reads
`API_TOKEN`; outgoing workers and clients read `API_SERVICE_TOKEN`. Compose maps
its configured `API_TOKEN` value to both. Without a configured token, public
submission/reads remain available, protected operations return 503, and event
collection is disabled. See [events](../events.md#configuration).

## Capture outbox

An outbox entry remains pending until an exact source-record receipt, including
when upload responses are lost. Keep complete `.bundle` directories and their
`record.json`/`body.data` together when restoring worker state. Rejected or
corrupt originals remain attributable in quarantine. Acknowledged cleanup can be
retried without blocking healthy delivery; retained cleanup bytes still count
toward the outbox quota.

## Workspace files and conversations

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

## Step lifecycle

Each workspace-using step creates a short-lived Temporal session. Temporal
assigns an available worker; a session-bound identity activity returns its helper
address. Manager Setup restores the selected saved copy before the business
activity starts. Manager Save then collects the entire execution/group, and
Cleanup removes working files only after Save succeeds. Manager activities run
on their own queue, outside the business-worker session. Native session admission
is one per worker, so Setup, business activity retries, Save and Cleanup are one
exclusive step run. Different flows interleave between steps; separate workers
run steps in parallel.

Ordinary business retries reuse the prepared working files. Save and Cleanup
retry independently without repeating business work. Manager activities default
to at most three attempts, also bounded by their scheduling deadline. Invalid
workspace requests fail immediately; a changed worker generation ends transfer
retries against that target. If Save exhausts its attempts or deadline, Cleanup
is skipped and source files remain on that worker for collection/recovery.
Worker storage is not the durability boundary.
A container restart within a pod retains `emptyDir`; pod replacement loses
uncollected files. The usual manager Save path is also used after terminal
business failure; there is no second failure-transfer mechanism.

The execution/group contains receipts, objects and `history-outbox` beside its
named workspaces. One existing worker-wide outbox/sender delivers originals
across all these directories with the existing shared quota, retry backoff and
acknowledgement rules. `HISTORY_OUTBOX_DIR` selects the worker's control/lock
location; transferable records live inside their execution/group. Cleanup leaves
pending capture available to that same sender. Unacknowledged originals are also
in saved copies and can be delivered after restoration; central ingestion
preserves their identities. Capture remains agent-message history, not a new
step-log archive.

A worker-wide filesystem lock lets workspace activities and outbox operations
finish before the helper transfers files. Its inode and process-control files
stay outside saved execution directories. SSH client keys are mounted only in
the manager and host keys only in helpers; neither belongs to agent mounts or
saved execution files.

## Save publication and retries

A later step restores the current execution/group on another worker. Named
folders, native histories, receipts, Git intents and pending capture move together.
Setup uses a clean worker destination and the manager's latest complete save,
including partial business work collected after a failed step. A supplied saved
reference establishes execution/group identity, not a historical rollback point.
Missing established current state fails explicitly; it never becomes an empty
first-use workspace.

Save rsyncs into a separate staging tree using the immutable current generation
as `--link-dest`, so unchanged files share storage and need not be transferred
again. It checks the worker generation before and after collection, finalizes the
new payload, then atomically replaces `current.json`. The previous complete save
remains usable until publication. Old payload removal is best-effort after
publication: failures log a warning and do not invalidate Save; subsequent Saves
can retry removal. Published files are never updated in place. This provides
process-restart recovery, not a hardware power-loss guarantee for every payload.

A retry of an already-published Save returns its original identity without
contacting a cleaned or lost worker. Durable ready receipts reconcile completed
collection interrupted before publication. Older superseded Save attempts cannot
rewind current. Completed Save identity/input mismatches fail explicitly; an
incomplete collection on the same basis may retry from a replacement worker.
Physical transfer targets are excluded from logical Save identity; a replacement
session can acknowledge the same completed save without overwriting its bytes.
Retirement leaves unpublished successor data intact while it is still based on
current, so a late duplicate request cannot erase collection awaiting publication.
Retried worker Cleanup also rejects a superseded Save.
Earlier-phase resets are unsupported; retry the interrupted step from current
state, or start a new execution for an earlier phase. New Saves after a supported
collection reset use its Temporal Run ID; replayed references keep their IDs.

## Worker loss and cancellation

Worker death fails its native session. The step then acquires a new Temporal
session and restores the latest complete saved state, with at most three
session attempts in the same graph visit. Recovered activity schedules have
distinct activity IDs; ordinary activity retries keep their schedule identity.
If a transfer or activity fails before Temporal detects session loss, the lifecycle waits up to one session heartbeat
window for that liveness decision before deciding whether to recover. Unsaved
work from the interrupted session is discarded; the interrupted step may run
again. Ordinary activity retries within a healthy session continue using its
current files. Once Save has returned a valid copy, losing the old worker during Cleanup never repeats
business work.

Cancellation stops session admission, Setup and business work. Manager activities
heartbeat so cancellation reaches an active SSH/rsync process. Collection after
business cancellation retains the reservation through bounded Save/Cleanup;
Setup does not shield a stuck transfer from the cancellation request.

## Deployment and upgrades

Compose starts four independently addressable development workers, a restricted
SSH/rsync helper for each, and one workspace manager. Development SSH keys are
automatically generated once into dedicated control volumes. Agent workers do
not mount these keys. Each worker has one exclusive step session at a time;
workers run steps in parallel. Only the manager's saved copies are the workspace
durability boundary.

The session-assigned worker supplies its transfer address; the manager has no
worker inventory or separate configuration file. Optional `WORKSPACE_STORE_ROOT`,
`WORKSPACE_SSH_KEY_FILE`, `WORKSPACE_SSH_KNOWN_HOSTS_FILE` and `WORKSPACE_SSH_PORT`
settings override its storage and SSH defaults. Factory definitions remain under
`config/`; Compose mounts the manager store and SSH files directly.
Keep `WORKSPACE_ROOT=/workspaces` on every worker so native agent conversation
paths remain stable. `WORKER_INSTANCE_ID` identifies the physical instance and
`WORKSPACE_ENDPOINT` names its SSH helper; these do not change logical `WORKER_ID`.
For Kubernetes, use a StatefulSet/headless Service for stable worker addresses,
worker `emptyDir` storage, and one manager PVC. Provision SSH Secrets through your
existing GitOps process; no setup service account or Kubernetes permissions are
needed. To generate files locally:

```sh
sh docker/workspace-bootstrap.sh .workspace-ssh/client .workspace-ssh/host \
  WORKER_HELPER_DNS_NAME
```

Mount the client directory read-only only in the manager, and the host directory
only in helpers. Replace the example host with each helper's real DNS name as
additional arguments. The script generates files only; it does not create
Kubernetes Secrets or contact the cluster.

The shared worker image includes Git, `gh`, Go, Node.js/npm, curl, and the Codex
and Claude CLIs. Extend it when workers need additional runtimes. Mount
configuration read-only and provide private writable working storage. Workers
create their own directories; no init container is required. Relative and
dangling source symlinks are supported when their resolved targets stay within
the source tree; escaping links are rejected.

Before replacing worker pods, stop new execution admission and let active step
lifecycles finish collection. An ordinary Kubernetes rolling update does not
provide that drain. Permanent manager-volume loss loses saved workspaces;
permanent API artifact-volume loss loses uploaded content despite database
references. Neither the API nor the manager needs Kubernetes API credentials.

Upgrade contracts as a coordinated cutover for new executions. Deploy the
API, orchestrator, workers, manager and configuration together. Drain existing
executions before changing manager storage semantics; old per-step layouts are
not migrated or selected as current automatically. Do not resume
old-contract histories on the changed interpreter. Former `workspace_owner` and
inline worker agent defaults have no compatibility aliases. The application does not
terminate old runs, reset databases or delete histories during this cutover.

## Backup validation

Validate backups by restoring into an isolated environment, applying any pending
service migrations, downloading a report through
`/api/executions/{id}/artifacts/{artifact-id}`, and resolving an original
through `/api/executions/{id}/source-records/{record-id}` for an agent/worker
record. Temporal originals remain internal. Test invocation recovery against
matching receipt identities and inputs. Do not infer hardware power-loss
guarantees from process restart tests.

## Logs

API, orchestrator, and worker processes write JSON logs to stdout using
`log/slog`; Temporal SDK logs use the same logger. Container log scraping can
send these records to Loki.

Each HTTP request has its own `request_id`. Once known, validated `execution_id`
and `workflow` fields enrich downstream context-aware logs and the request
completion record. Execution IDs are assigned before configuration resolution.
Activity logs carry `execution_id`, `step_id`, `visit`, `worker_id`,
`worker_revision`, and `workflow_digest`, plus `activity_id`, `activity_type`,
`temporal_run_id` and `attempt` from Temporal. Activity failures preserve the
original error for retry classification. These scopes are rebuilt at process
boundaries from explicit execution/invocation data. Workflow code uses
Temporal's replay-aware logger.

Process stdout/stderr reach their matching container streams independently of
event capture, including Claude. JSON log entries carry base64 bytes in at most
16 KiB input chunks, stream identity, byte offset and available
execution/session correlation. Codex, Claude, and mock originals, supplied
context, final answers and acceptance outcomes reach the API through
authenticated HTTP. See [events](../events.md) for capture and live output,
and [backup validation](#backup-validation) for restore checks.

Process stdout/stderr emission is tested locally. Verify deployed collection,
Grafana/Loki arrival, correlation labels and retention independently. Local
tests do not establish deployment log retention.

## Isolation boundaries

Manager storage and SSH keys are separated from agent mounts. Agent commands
have no separate Temporal authorization or network identity:
they share the business worker's Temporal reachability. Filtering inherited
environment variables also does not isolate credentials from arbitrary code in
the worker pod. Stronger control-plane
isolation is a follow-up; separate file mounts are not an absolute sandbox.
