# Storage and recovery

PostgreSQL stores work items, frozen team assignments, conversation bindings,
delegation references, expert response events, sandbox progress and River jobs.
kagent owns execution state, answers and conversation history.

## Work items and actors

Each `work_items` row holds the repository settings and team key and name
selected at creation. The deployment supplies the Kubernetes namespace.

| Table | Relationship and purpose |
| --- | --- |
| `work_item_experts` | One row per assigned agent, keyed by `(work_item_id, expert_id)`. The required `agent_id` retains the assigned catalogue Agent UUID across archival and same-name replacement. Creation inserts one foreman. A unique index on rows with `is_foreman` prevents a second. Each session belongs to one assignment across the workspace. |
| `work_item_sandboxes` | At most one row per item. A configured template starts with a null status until preparation is requested. |
| `delegations` | Each delegation references an assigned expert by `(work_item_id, expert_id)`. Its dispatch status describes local delivery. kagent owns the answer. |
| `delegation_dispatches` | One row per pending message. Continuations share the original delegation ID. Position orders sends across the work item. |
| `delegation_response_events` | A UUID identifies each accepted webhook. A unique constraint on delegation ID and body hash prevents duplicate processing jobs. |

Briquettes saves `session_id` and `prepared_revision` together on the assignment.
The revision identifies the configuration kagent prepared for that session.
It can differ from the Agent's latest revision. If the returned Agent UUID
differs from the assignment or the revision is missing, Briquettes leaves the
assignment unbound. kagent may already have created an unused session.
Briquettes leaves it in place because deleting it can invalidate the request ID
used for recovery.

The JSONB payload may include expert messages and artifacts. Treat database
backups as containing conversation content. Briquettes retains processed events.
A null `processed_at` means processing is outstanding. A timestamp means the
worker either queued a notification or determined that none was needed.
Check the separate `notify_foreman` job for delivery failures.

The `actors` table identifies a caller by `(issuer, external_id)`. A verified
GitHub login stores the numeric GitHub ID as text and refreshes `display_name`
with the current login, without the leading @. Older sessions cannot overwrite
that name. A later join shows the latest verified handle.

Other identities are recorded when they create, complete or cancel work.
A foreman session with its own provider UID gets a row on completion.
Assigning a team, opening a conversation or sending a task creates no actor.
The database stores no login credentials in these records.

`created_by` and `created_at` record creation. A retry with the same creator
and request ID reuses the original work item. Open items have no closure
fields set. Completed and canceled items require both `closed_by` and
`closed_at`. The status identifies which action closed the item.

```sql
SELECT w.id, w.status, w.created_at, creator.display_name AS created_by,
       w.closed_at, closer.display_name AS closed_by
FROM work_items w
JOIN actors creator ON creator.id = w.created_by
LEFT JOIN actors closer ON closer.id = w.closed_by;
```

## Agent catalogue

Helm runs `briquettes controller` in a separate Deployment. Set
`briquettes.catalogueReplicas` independently of the API replica count. One
replica is sufficient. Additional replicas elect a leader through the
release's `-catalogue` Lease. Only the controller needs watch permissions.

### Data and permissions

The controller watches Agents, Harnesses, AgentTemplates, ModelConfigs and
EgressPolicies in the release namespace. It records explicit policy grants,
destination origins and header names. It excludes credential values and
references. An Agent can report `Ready` while `EgressPoliciesApplied` is
false. Check kagent for effective access.

The catalogue retains current resource `generation` separately from status
`observed_generation`. Profile readiness compares the Ready condition against the
current generation, so an older successful observation reports Pending beside
new desired configuration. Migration 12 adds the nullable current generation;
existing rows report Unknown until the controller observes them again. The
migration preserves conditions, observed generations and prepared revisions.

The controller can list and watch **all ConfigMaps in the namespace**.
It sends the selector `kagent.dev/prompt-library=true` with both requests.
The Role grants no ConfigMap writes or Secret access.

Treat the label as permission to copy every text key in `data` into
PostgreSQL, even when no template uses the library. Removing the label,
key or ConfigMap archives the last stored text. Protect backups accordingly.
They also contain direct system prompts from named AgentTemplates.

### Troubleshooting stale or missing data

Check the Lease holder and controller logs for cache, permission or database
errors. Reconciliation errors identify the operation (cache read, MCP discovery,
or catalogue update) and report access failures and timeouts without logging
resource bodies. The leader waits for all watched caches to sync before processing
changes. A failed resource retries independently. Restarting the controller
forces a fresh list and checks for resources deleted during downtime.
Unchanged rows retain `last_seen_at`, so use the Lease to check liveness.

A missing dependency leaves its declared name in the catalogue until the
target appears. Check the namespace, kind and name of the target. For prompt
libraries, also check the label. Inline Agent templates are excluded.
Archived Agents retain their links even when a new Agent reuses the name.
A ModelConfig with an empty model string retains its identity and links.
Rolling back migration 000011 requires all stored model strings to be nonempty.

## Browser sessions

SCS stores browser sessions and short-lived GitHub OAuth challenges in the
`sessions` table. It hashes session tokens before storage and removes expired
rows periodically. The session data includes the verified GitHub user ID and
login or OAuth challenge state. The GitHub identity resolves to the same durable
actor across browser sessions. Browser sessions use PostgreSQL across Briquettes
replicas and restarts. A database restore may restore still-unexpired session
records.

## Installation and backup

Use a dedicated database on an existing PostgreSQL instance and a direct or
session-pooled connection. Briquettes uses session advisory locks around provider
operations. Helm runs `briquettes migrate` automatically in each pod's init container.
A dedicated PostgreSQL connection holds an advisory lock across the embedded
golang-migrate scripts and River migrations. Other starting replicas wait and
then check for outstanding versions. A failed migration blocks the new pod.
Inspect the `migrate` container logs before retrying a failed deployment.
Use a rolling update only when existing writers can use the new schema.
For incompatible changes, stop writers and back up the database before
migrating. Resume writes after the new schema and application are ready. For standalone execution, run `briquettes migrate` before starting Briquettes.
Compose stores development data in the `postgres-data` volume.

Back up and restore the whole database, including the job tables. Stop workers
before restoring. Review outstanding jobs against provider state before restarting,
since restoring an older backup can lose acknowledgments for external actions.
Monitor failed jobs and queue age. Check unconfirmed sends with the provider
before resubmitting them. Jobs contain message bodies, so protect database and
backup access as carefully as the messages themselves.

## Rolling out the database and browser changes

1. Finish active work, account for owned sandboxes and save any local drafts.
   This release starts with fresh work items. The browser keys drafts and
   recovery messages by user ID under a new storage key.
2. Provision the database and set `briquettes.databaseUrlSecret.name` to the name of
   a namespace-local Secret. Set `briquettes.databaseUrlSecret.key` if the URI is
   stored under a key other than `uri`. The chart supplies
   `BRIQUETTES_DATABASE_URL` to both containers. The database role needs schema
   privileges for automatic migration.
3. Set `briquettes.authentication.browserOrigin` to the public HTTPS origin.
   Outside Helm, set `BRIQUETTES_BROWSER_ORIGIN`. Keep the private callback and
   MCP origin separate.
4. Deploy the API and web assets together. Reload open browser tabs. Custom
   browser clients must send `X-Briquettes-User-ID` on writes using the signed-in
   user's ID from the shell. The server still authenticates the session cookie.

## Accepted work and restart

Accepted provider references survive a worker restart. If an MCP send
acknowledgment is lost, check the expert's requests on the work item and reuse
the recorded response ID. A confirmed busy rejection can be retried with the
same message ID. An unconfirmed send may have started work, and retrieving an
answer requires an accepted provider reference.

If a notice is delayed or unavailable, use the expert's read tool with the
original response ID. Closing a work item stops pending dispatch and notice
delivery.

## Retention and completion

Each conversation belongs to one work item. Creation commits its foreman
binding before returning. Collection and detail reads use the same database.
Completed and canceled items remain available until explicitly removed.
kagent retention independently limits history and answer availability.

Completion records the summary and caller and schedules sandbox cleanup.
Equal retries by the owning foreman return retained state. Conflicting
summaries fail. Use a new work item for new tracked work.

## Sandbox preparation

Briquettes privately freezes the repository's optional sandbox template
binding and retains its stable creation request, provider sandbox reference,
clone process reference and outcome. The public item
exposes only preparation status, expiration and bounded failure. An accepted
request survives cancellation of its HTTP/MCP wait. Repeated requests return
that same state and never automatically replace failed preparation.

Lifecycle creation retries use identical inputs and request identity. Starting
the clone has one attempt. A lost start response or database acknowledgment
records uncertainty instead of starting another clone. Once its process reference
is recorded, output observation can reconnect without starting work. Loss of the recorded clone process, expiry and unsuccessful clone exits fail
preparation. Completed process handles can later be evicted independently of
repository files; a missing handle fails that process operation, without
invalidating the entire sandbox. The worker resumes from the recorded process reference.

After preparation, Briquettes sends a ready/failed message to the existing foreman
session. Busy and transient delivery errors retry with exponential backoff
from one second up to thirty seconds while the item remains open. Retries use
the same message ID so kagent can deduplicate an uncertain delivery. Permanent
rejections are retained/logged separately; sandbox readiness remains available
on the work item.

Completion and cancellation stop new preparation steps and notification attempts.
Preparation and deletion share a per-item advisory lock. Closure waits for an
active attempt to finish, including a late sandbox identity. Cleanup deletes the
recorded instance even if preparation failed. The first cleanup attempt records a
two-minute deadline and each deletion attempt has at most thirty seconds. Transient
failures and active-operation conflicts retry; only confirmed deletion or absence
records deleted. Expired instances require the same confirmation. Permanent failure
or budget exhaustion records sandbox status error and relies on existing expiration.
Unknown identity also records sandbox status error without repeating creation for recovery.

REST/MCP retained item details expose optional `sandbox` with one `status`:
preparing/prepared/deleting/deleted/error, optional expiration, and a public
`error` explanation bounded to 4,096 UTF-8 bytes. Provider references remain private.
Cleanup failure cannot alter completed/canceled status or erase the completion summary.
Items without a sandbox request have no sandbox summary. Expert completion alone
does not delete the shared environment. Work-item records and conversation history
remain available after deletion. There is no separate orphan sweeper.

Briquettes requests a 24-hour lifetime when creating a sandbox, rather than inheriting
kagent's one-hour default. The installation's maximum TTL must allow 24 hours.
Existing sandboxes retain their recorded expiration. Kagent's native expiration
remains the fallback when closure cleanup is unconfirmed; activity does not extend
lifetime and there are no renewal, replacement or suspend/resume tools in this
increment.
Work items may retain a ready summary after native expiration; expert
tools check live readiness/expiration before guest I/O.

Expert sessions are created and recorded before their first message is dispatched,
so immediate tool calls can resolve their item. Routing uses the unique conversation index and checks
the recorded participant against the frozen team before granting access.

## Local-style sandbox tools

The sandbox file/command tools use existing kagent process/file primitives.
Interactive calls run synchronously. A lost start response may
leave a running command; never automatically repeat that start.

Shell calls wait briefly, then return a handle. Returned handles can be observed
or cancelled through any Briquettes replica. Briquettes keeps no command index or
receipt files: preserve the returned handles. A lost start response may leave a
command running without a recoverable handle; report that uncertainty rather
than automatically repeating the command. Native status/output remain in the
guest's registry and spool. A guest restart loses process state, and retention
can prune completed processes. These appear as `unknown`, not success.

Cancelling an observation or losing Briquettes does not terminate the command.
Explicit cancellation requests TERM and then KILL if needed and attempts to
confirm exit. The Bash wrapper requests TERM cleanup of ordinary background
children when the shell exits; detached jobs are not guaranteed cleanup.
Briquettes adds no command execution deadline. The pinned guest's existing one-hour
process watchdog and native output/concurrency/retention limits remain in force.
Sandbox expiration or suspension can interrupt commands sooner.

Experts retain command handles and finish or cancel their own commands before
handoff. Work-item completion/cancellation deletes the entire sandbox through the
lifecycle above. Provider deletion removes files and terminates remaining sandbox
processes, potentially interrupting operations accepted before closure. There is
no separate guest-command drain; new access to closed items is rejected. If
deletion is unconfirmed, existing expiration remains the fallback. Individual
commands do not send completion notifications.

File transfers remain confined by the guest root. Reads and edits remain bounded;
concurrent edits are coordinated by the foreman and interrupted writes may be
partial. Listing/search use synchronous utilities with their existing cleanup.

## Work-item cancellation

`POST /api/work-items/{id}/cancel` records cancellation and queues cleanup
before acknowledging. Workers wait for in-flight sends to settle and cancel
active tasks in every recorded conversation, with up to three attempts per
session within a minute. Failures are logged. Provider outages or later
external messages can leave active execution. Sandbox deletion runs independently.

## Workspace recovery

The web API adds no transcript database or process-local conversation registry.
Provider session discovery restores foreman conversations after Briquettes restarts;
retained work-item records restore expert relationships. Each system’s retention
still applies independently. An expired work item can make its expert scope
unavailable even when the provider retains the session.

The browser stores composer drafts locally by conversation ID. Drafts remain on
that browser/device. Ordinary Send clears the composer immediately and retains
a separate local recovery copy in the transcript. You can write a newer draft
while awaiting acceptance. Recovery never overwrites it.

Retry an uncertain work-item creation with the same request ID and fields.
Briquettes reuses the recorded work item and Foreman conversation. The browser
submits the first message after receiving a successful creation response.

Edit message restores text only while that delivery is still definitely Not sent.
Applying an edit consumes the recovery action; a later composer remount cannot
restore that old text after a successful retry or after the user clears it.
Canonical acceptance also prevents a pending recovery action from restoring text.

The transcript uses the same status divider for submission and agent execution:

- **Sending…**: creation or submission is in flight. One ordinary send is allowed
  at a time; agent-busy and incomplete-history restrictions still apply.
- Once the provider accepts the message, or its exact request entry is found in
  canonical history, the divider shows the reported execution state: **Queued**,
  **Working**, **Completed**, or another outcome. Acceptance does not imply
  completion, and no separate Sent receipt remains beneath the message.
- **Not sent**: a definite rejection, with an explanation below the divider, Edit message, and
  Retry send. Editing/retrying keeps that request's identity. A creation failure
  also shows Not sent because no message submission was attempted; Retry send
  checks the same creation request before submitting.
- **Delivery unconfirmed**: a transport, server, or malformed-response failure
  leaves acceptance unknown. Check again reads current conversation history.
  Neither it nor live reconnects automatically resend the message.

Reconciliation uses the submitted message ID as the user-entry ID, separately
from the returned encompassing task ID. Equal text never proves identity.
Acknowledgments without text and refreshes that omit a task cannot erase the local
copy. Missing provider entry IDs and bounded history can prevent exact
reconciliation indefinitely: absence is not evidence of failure, and there is no
message-ID lookup endpoint.

Unreconciled recovery records use browser session storage on a best-effort basis.
Reloaded in-flight records become unconfirmed, never automatic retries. If a
reload interrupted first-session creation before its ID was saved, Check again
opens the conversation list for inspection. Drafts and recovery are not guaranteed
across reloads, storage denial/quota limits, or device changes. Structured question
forms retain their existing submission behavior.

## Worker pool reconfiguration

The chart's named pools replace the former single `<release>-pool` resource.
Publish the matching chart before migrating consumer values. During a coordinated
maintenance window, finish or stop existing work and scale the old pool down
before removing it. Prepared agent sessions and existing standalone sandboxes can
retain their original pool reference; changing a Harness or SandboxTemplate does
not move them automatically. Start fresh sessions and sandboxes for the new
bindings, then verify the generated worker Pods and Substrate's reported capacity.
Do not treat a successful Helm render as evidence that old work has moved safely.

Worker Pod requests govern Kubernetes scheduling. Its limits establish shared
actor admission capacity, whereas external kagent runtime/sandbox settings size
each actor. Keep runtime overhead inside the worker budget. With gVisor, durable
workspace contents and temporary files consume the actor's memory together with
processes; `/tmp` is capped at half its memory limit without reserving that half
in advance. Larger worker limits alone do not enlarge individual sandboxes.

Native WorkerPool node affinity constrains eligibility but does not guarantee
one worker per node. Check placement and resource pressure after rollout. For
maintenance, scale every chart-owned pool down; do not scale unrelated kagent
pools except through their own maintenance procedure.

### Agent resource reconfiguration

The chart's native resource maps replace role-specific model, tool and compaction
values. Review the rendered resource references before upgrading. The default
spec/implement/review Agents now share `<release>-codex`; Briquettes MCP is registered
as `<release>-briquettes`; infrastructure MCP registrations become `<release>-kubernetes`
and `<release>-grafana`. Finish or stop active work before retiring old resources,
and start fresh conversations to use the new Harness/template/model/tool bindings.
Existing sessions retain their prepared revisions. Changing GitHub MCP access does
not change sandbox Git credentials under `git.githubCredentials`.
