# Storage and recovery

Use this guide to deploy, upgrade, back up, or recover Briquettes. Start with the
[README](../../README.md#run-the-demo-locally) for local Compose setup, or the
[architecture guide](../how-it-works.md) for process responsibilities.

## Deployment and upgrades

CI publishes the application image to
`ghcr.io/ember-workbench/briquettes/briquettes` and the transfer helper to
`ghcr.io/ember-workbench/briquettes/workspace-transfer` after checks pass.
Same-repository pull requests publish `dev-pr-<number>-<short-sha>` and
`sha-<short-sha>` tags. Builds from `main` publish `v0.<build-number>.0`,
`0.<build-number>.0`, `sha-<short-sha>`, and `latest` tags for both images.
Use matching version tags when deploying the application and helper.

Publishing uses the workflow's `GITHUB_TOKEN` with `packages: write`; no separate
registry publishing secret is needed. New GHCR packages default to private.
For private images, deployment hosts need GHCR credentials with `read:packages`
access. Package visibility and deployment image references are managed separately
from this workflow. Local Compose continues to build images from source.

Run `migrate` with `DATABASE_URL` before starting the API. API startup checks the
schema but does not apply migrations; Compose runs migration as a separate service.

Deploy the API, orchestrator, workers, workspace manager, and matching configuration
together. Before replacing workers or changing execution/storage contracts, stop
new execution admission and let active lifecycles finish collection. A rolling
container replacement alone does not provide that drain. Resume histories only
with a compatible interpreter and saved-state layout.

For each agent worker, provide:

- A private writable `WORKSPACE_ROOT`, kept at `/workspaces` so native resume
  paths remain stable.
- `WORKER_ID` selecting its factory definition, a distinct `WORKER_INSTANCE_ID`,
  and a `WORKSPACE_ENDPOINT` naming its transfer helper.
- The factory config, model credentials, and API publication credentials.
- A restricted transfer helper sharing its working volume and filesystem lock.

The manager needs persistent saved-workspace storage and SSH access to helpers.
The assigned worker supplies its helper address; no worker inventory is needed.
`WORKSPACE_STORE_ROOT`, `WORKSPACE_SSH_KEY_FILE`, `WORKSPACE_SSH_KNOWN_HOSTS_FILE`,
and `WORKSPACE_SSH_PORT` override manager defaults.

Compose creates four development workers and their helpers, generates SSH keys
into control volumes, and runs one manager. For another deployment, generate
Briquettes's helper keys locally with:

```sh
sh docker/workspace-bootstrap.sh .workspace-ssh/client .workspace-ssh/host \
  WORKER_HELPER_DNS_NAME
```

Pass every helper's DNS name as an additional argument. Mount client keys only
in the manager and host keys only in helpers. The script creates local files;
your deployment provisions their mounts and permissions.

The worker image includes Git, `gh`, Go, Node.js/npm, and the Codex and Claude
CLIs. Extend it if target repositories require other runtimes.

## Database and durable stores

| Store | Contents | Persistence requirement |
| --- | --- | --- |
| API PostgreSQL (`DATABASE_URL`) | Plans, executions, visits, attempts, sessions, and events | Keep across API replacements |
| API artifact directory (`ARTIFACT_DIR`) | Uploaded originals and reports referenced by the database | Back up consistently with PostgreSQL |
| Manager saved-workspace volume | Latest complete execution files, native histories, receipts, and pending capture | Keep across manager replacements |
| Worker directories (`WORKSPACE_ROOT`) | Current working files between restore and save | Unsaved files can be lost when a worker is replaced |

The manager retains saved workspaces after success, failure, and cancellation.
Scheduled retention and archive downloads are not implemented. Removing manager
storage loses saved workspaces; removing artifacts loses content even if its
database references survive.

Database credentials belong to the API and maintenance commands. Workers use
`API_SERVICE_URL` and `API_SERVICE_TOKEN`; the token matches the API's `API_TOKEN`.
See [event configuration](../events.md#configuration) for authentication behavior.

## Backup validation

Back up application PostgreSQL, API artifacts, manager storage, and Temporal's
own persistence. Preserve complete execution directories, including native
history, receipts, and pending capture records.

Validate a restore in an isolated environment:

1. Restore the stores and apply pending application migrations.
2. Read a retained execution through the API.
3. Download a report through `/api/executions/{id}/artifacts/{artifact}` and
   inspect an agent/worker original through `/api/executions/{id}/source-records/{record}`.
4. Verify workspace recovery with matching execution identity, saved receipts,
   and compatible native agent history.

A process-restart test does not establish a hardware power-loss guarantee.

## Worker loss and cancellation

| Failure | Recovery behavior |
| --- | --- |
| Business activity fails | Retries use the same working files within that visit |
| Worker session is lost | Up to three session attempts restore the latest complete manager save; unsaved changes can be lost |
| Save fails | Transfer retries do not repeat completed business work; exhausted Save leaves worker files in place and skips Cleanup |
| Worker is lost after confirmed Save | Cleanup recovery does not repeat completed business work |
| Required saved state or native history is missing | Fails explicitly instead of creating an empty replacement |

Cancellation stops new session admission, restore, and business work. Bounded
collection can save partial work before releasing the worker. Inspect the failed
execution and service logs before replacing volumes or discarding worker files.

## Step lifecycle

Each workspace step reserves one worker through a Temporal session:
**restore → business activity → save → cleanup**. The worker remains reserved
until transfer completes. Other workers can run independently, and a later step
can use another replica. GitHub steps use ordinary queue dispatch.

Manager Save also collects partial work after a terminal business failure.
Worker storage is temporary; the latest complete manager save is the durability
boundary. See [architecture](../how-it-works.md#retry-and-workspace-lifecycle)
for the distinction between retries, polling, and graph visits.

## Workspace files and conversations

A workspace is identified by execution, storage group, and name. Its checkout is
at `WORKSPACE_ROOT/executions/<execution>/<group>/workspaces/<name>/workspace`.
Sharing a directory does not share native agent conversations: resume homes and
exact native IDs are retained separately by configured step and runtime.

Keep checkouts, identity markers, histories, accepted reports, and receipts
together. Fresh-mode homes are removed after invocation. Retries preserve later
edits and use accepted-answer receipts to avoid repeating an already accepted call.

## Save publication and retries

The manager collects into staging, using unchanged files from the current save
as an rsync basis, then atomically publishes `current.json`. The previous complete
save remains usable until publication. Old payloads are removed afterward;
small idempotency receipts remain. Published files are never edited in place.

Current saves live under
`<manager-root>/executions/<execution>/<group>/copies/<save-id>`. A repeated Save
returns its original receipt; an older Save cannot rewind the current state.
Established state is never silently recreated as a first-use workspace.

## Capture outbox

Agent originals remain pending until the API acknowledges their exact source
records. Pending capture travels with execution state and can be delivered after
restoration. Preserve each `.bundle` directory with its `record.json` and
`body.data`; rejected or corrupt originals remain attributable in quarantine.

## Logs

Services write structured JSON logs to stdout. Use `execution_id`, `step_id`,
visit, activity attempt, and worker fields to correlate work. The API also logs
HTTP `request_id`. Process stdout/stderr and captured agent history are separate
streams; see [events](../events.md) for the dashboard view.

Your deployment owns log collection and retention. Local emission tests do not
establish that deployed logs are collected or retained.

## Isolation boundaries

Manager storage and SSH keys are outside agent mounts. Agents still share their
worker's OS/container permissions and Temporal network reachability. Separate
mounts and filtered environment variables do not isolate arbitrary code from
other credentials in that worker.
