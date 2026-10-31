# API service storage and recovery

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
features; this change does not remove old executions automatically.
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
retries against that target. If Save exhausts its attempts or deadline, Cleanup is not called and the source files remain on that
worker. This is retention for collection/recovery, not durable worker storage.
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
Retried worker
Cleanup also rejects a superseded Save. No new workflow activities are added.
Earlier-phase resets are unsupported; retry the interrupted step from current
state, or start a new execution for an earlier phase. New Saves after a supported
collection reset use its Temporal Run ID; replayed references keep their IDs.
Worker death fails its native session. The step then acquires a new Temporal
session and restores the latest complete saved state, with at most three
session attempts in the same graph visit. If a transfer or activity fails before
Temporal detects session loss, the lifecycle waits up to one session heartbeat
window for that liveness decision before deciding whether to recover. Unsaved work from the interrupted
session is discarded; the interrupted step may run again. Ordinary activity
retries within a healthy session continue using its current files. Once Save
has returned a valid copy, losing the old worker during Cleanup never repeats
business work.

Cancellation stops session admission, Setup and business work. Manager activities
heartbeat so cancellation reaches an active SSH/rsync process. Collection after
business cancellation retains the reservation through bounded Save/Cleanup;
Setup does not shield a stuck transfer from the cancellation request.

Before replacing worker pods, stop new execution admission and let active step
lifecycles finish collection. An ordinary Kubernetes rolling update does not
provide that drain. Permanent manager-volume loss loses saved workspaces;
permanent API artifact-volume loss loses uploaded content despite database
references. Neither the API nor the manager needs Kubernetes API credentials.

This is a clean configuration/interpreter cutover for new executions. Deploy the
API, orchestrator, workers, manager and configuration together. Drain existing
executions before changing manager storage semantics; old per-step layouts are
not migrated or selected as current automatically. Do not resume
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

This first cut separates manager storage and SSH keys from agent mounts. It does
not add Temporal authorization or a separate network identity for agent commands:
they share the business worker's Temporal reachability. Stronger control-plane
isolation is a follow-up; separate file mounts are not an absolute sandbox.

Claude stdout is captured through an invocation-owned temporary file, tailed
into the existing log/capture writers while the process runs. This prevents
nonblocking CLI output bursts from being truncated by pipe backpressure at exit.
The file is removed after output drains. A missing terminal result remains an
activity error; narrative output is never substituted for a structured decision.
