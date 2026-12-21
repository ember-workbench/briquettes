# Storage and recovery

PostgreSQL stores repositories, Agent teams, work items, team assignments, conversation links, delegation
references, response events, sandbox progress, browser sessions, and River jobs.
kagent stores execution state, answers, and conversation history. Each system
has its own retention policy.

## Work items and actors

| Table | Purpose |
| --- | --- |
| `work_items` | Repository settings, team identity, and work item lifecycle. |
| `work_item_experts` | One row per assigned agent. Retains the Agent UUID, deployed name, conversation ID, and prepared revision. |
| `work_item_sandboxes` | At most one row per work item. Contains the preparation and cleanup state. |
| `delegations` | References from a work item to its expert requests and provider tasks. |
| `delegation_dispatches` | Pending messages and their order within a work item. |
| `delegation_response_events` | Accepted response webhooks and their processing state. |
| `actors` | Verified identities for lifecycle attribution. |

The work item stores the creator and creation time. On closure it also stores
the actor who closed it and the closure time. The actor record identifies the
caller by issuer and external ID. GitHub logins update the display name from the
verified login. These records contain no login credentials.

Use the following query to inspect work item creation and closure attribution.

```sql
SELECT w.id, w.status, w.created_at, creator.display_name AS created_by,
       w.closed_at, closer.display_name AS closed_by
FROM work_items w
JOIN actors creator ON creator.id = w.created_by
LEFT JOIN actors closer ON closer.id = w.closed_by;
```

Response events can contain expert messages and artifacts. A null `processed_at`
indicates that processing is pending. A timestamp indicates that Briquettes processed
the event. Check the separate `notify_foreman` job for delivery failures.
See [response notifications](../events.md) for delivery behavior.

## Agent catalogue

Helm runs `briquettes controller` in a separate Deployment. Set
`briquettes.catalogueReplicas` independently of the API replica count. One replica
is sufficient. Additional replicas elect a leader through the release's
`-catalogue` Lease. Only the controller needs resource watch permissions.

### Data and permissions

See [Agent directory and profiles](../how-it-works.md#agent-directory-and-profiles)
for the resource sources. The controller records explicit policy grants, origin
URLs, and header names. It excludes credential values and references. The Ready
condition can report success even if `EgressPoliciesApplied` is false. Check
kagent for effective access.

The controller can list and watch all ConfigMaps in the deployment namespace.
It sends the `kagent.dev/prompt-library=true` selector with both requests.
The Role permits no ConfigMap writes or Secret access.

Add the prompt-library label only to ConfigMaps that Briquettes can copy into its
database. Briquettes stores every text key in `data`, even when no template uses it.
When a label, key, or ConfigMap is removed, Briquettes archives the last text.
Database backups also contain direct AgentTemplate instructions. Protect access
to the database and backups.

### Troubleshooting stale or missing data

1. Check the Lease holder to identify the active controller.
2. Check its logs for cache, discovery, permission, and database errors.
3. Check the namespace, resource kind, and name of any missing dependency.
4. For a missing prompt library, also check its label.
5. If necessary, restart the controller to request a fresh resource list.

A restart also checks resources deleted while the controller was unavailable.
The controller waits for all watched caches to synchronize before it processes
changes. A resource update failure retries independently. An unchanged row can
keep an old `last_seen_at` value. Use the Lease to check controller activity.

Declared references remain in the catalogue until the resources become available.
The readiness check compares the observed generation with the current generation.
An older Ready observation can show Pending for new desired configuration.

## Repository catalogue

Check the `sync_repositories` River job when discovery stops. Briquettes retains
the last successful scan. Check the installation access and the mounted token
file. See the [chart guide](../../charts/briquettes/README.md#git-authentication).

## Team configuration cutover

Before the first deployment with stored Agent teams, stop new work item creation.
Use the old Briquettes version for these steps.

1. Cancel or complete all open work items.
2. Wait for work item jobs and sandbox cleanup to finish.
3. Check for remaining owned sandboxes and delete them through kagent.
4. Stop the Briquettes API replicas and their workers.
5. Delete the work item conversations in the Briquettes namespace through kagent.
6. Back up the database.
7. Install the new version with the installation token Secret configured.

The migration clears the work item records and dependent data. It retains
authentication and Agent
catalogue records. The repository catalogue and Agent teams start empty on the
first installation of this feature. Briquettes discovers repositories after startup.

## Browser sessions

SCS stores browser sessions and OAuth login challenges in the `sessions` table.
It hashes session tokens before storage and removes expired rows periodically.
The session data includes the verified GitHub user ID and login, or the OAuth
challenge state. Active sessions survive API replica changes and Briquettes restarts.
A database restore can restore sessions that have not expired.

## Installation and backup

Use a dedicated PostgreSQL database and a direct or session-pooled connection.
Briquettes uses session advisory locks during provider operations. Give the database
role the schema permissions necessary for migrations.

Helm runs `briquettes migrate` in an init container. A dedicated database connection
holds an advisory lock while it runs the Briquettes and River migrations. Other
starting replicas wait for the lock. If a migration fails, the new pod cannot
start. Check the `migrate` container logs before you try the deployment again.

For standalone execution, run `briquettes migrate` before starting Briquettes.
Compose stores local database data in the `postgres-data` volume.

Use a rolling update only if existing writers can use the new schema. If they
cannot, stop writers and back up the database before migration. Start the new
application after the migration succeeds.

Back up the complete database, including the job tables. Protect the backups
because jobs and response events contain message data. To restore a backup:

1. Stop all database writers, including the API, its workers, and the catalogue
   controller.
2. Restore the full database.
3. Compare outstanding jobs with provider state before you resume processing.
4. Start the API and the catalogue controller.
5. Monitor failed jobs and queue age.

An older backup can lose recorded confirmation of an external operation. Check
unconfirmed sends with the provider before you submit them again.

## Accepted work and restart

Provider references that Briquettes records survive a worker restart. If the send
confirmation is lost, read the recorded delegation in the work item. Use the
original delegation ID to check its state. An unconfirmed send can have started
work. Briquettes can read the answer only if it recorded the provider task reference.
A confirmed busy rejection allows a retry. See
[messaging and responses](../workflow-contract.md#messaging-and-responses).

If a notice is unavailable, use the expert response tool with the original
delegation ID. Closing a work item stops pending dispatch and notice delivery.

## Retention and completion

Completed and canceled work items remain in PostgreSQL until removal.
Provider retention can remove answers or history independently of the work item.
Use a new work item for new tracked work. See
[completion and cancellation](../workflow-contract.md#stored-record-completion-and-cancellation).

## Sandbox preparation

Briquettes retains the sandbox creation request, provider reference, clone process
reference, expiry, and result. Creation retries use the same inputs and request
identity. The clone has one start attempt. If its start response or database
confirmation is lost, Briquettes records uncertainty. After Briquettes records a process
reference, the worker can reconnect to observe it.

If the clone process is unavailable, expires, or exits unsuccessfully, preparation
fails. The Foreman can read the result even if the notice fails to arrive.
See [sandbox outcome messages](../events.md#sandbox-outcome-messages).

During closure, preparation and deletion share a per-item advisory lock.
Cleanup waits for active preparation to settle and deletes the recorded sandbox,
including a sandbox left by failed preparation. The deletion budget is two
minutes from the first scheduled attempt, including retry delays. Each attempt
has a maximum of 30 seconds. The deadline survives worker restarts.

Briquettes records `deleted` only after the provider confirms deletion or absence.
If permanent failure or the retry deadline prevents confirmation, Briquettes
records `error` and relies on native expiry. If the sandbox ID is unknown,
Briquettes records `error` without repeating creation. See the
[sandbox lifecycle contract](../workflow-contract.md#sandbox-preparation-and-tools).

Briquettes requests a sandbox lifetime of 24 hours. Set the installation's maximum
TTL to at least 24 hours. Activity does not extend sandbox lifetime.
An expired sandbox can retain its recorded preparation summary. The tools check
live readiness and expiry before they permit guest I/O.

## Local-style sandbox tools

If an observation connection ends, use the same handle and last output offsets
to read again through any Briquettes replica. If the process record is unavailable,
inspect the repository state before you try again. If you did not receive a
command handle, check the sandbox for signs of execution. Use the cancellation
tool to stop a known command. See
[file and command behavior](../workflow-contract.md#file-and-command-behavior).

## Work item cancellation

Briquettes waits for in-progress sends to settle before it cancels active tasks.
It makes up to three cancellation attempts per recorded conversation within one
minute. Each attempt has a maximum of 30 seconds. It logs failures and retains
the canceled work item status.

A provider outage or later external task can leave execution active.
Check provider state when cancellation fails. Sandbox deletion runs independently.

## Workspace recovery

Briquettes reads saved Foreman and expert conversation links after an API restart.
The browser stores drafts by user and conversation on the current device.
Recovery does not overwrite a newer draft.

If work item creation fails, inspect the error in the creation form. Select
**Create work item** again with the same fields while that form remains open.
The form reuses the original request ID. If you reload the page after an
uncertain creation, check the work item list before creating another item.

The composer keeps a recovery copy of each submitted message in the transcript.
Use the actions in the transcript to recover message delivery.

| Display status | Action |
| --- | --- |
| **Sending…** | Wait for submission to finish. |
| **Queued**, **Working**, or a task outcome | Read the task state. |
| **Not sent** | Use **Edit message** or **Retry send**. |
| **Delivery unconfirmed** | Use **Check again** to inspect current history. |

Edit or retry a message only after a definite rejection. A repeated send keeps
its original message ID. The browser reconciles the sent message by this ID.
Matching text does not establish acceptance. Incomplete history can prevent
reconciliation. **Check again** and stream reconnection do not repeat the message.

The browser keeps message recovery records in session storage when available.
After reload, a send that was in progress becomes unconfirmed. Browser storage
limits or device changes can remove recovery data.

## Worker pool reconfiguration

A change to a Harness or SandboxTemplate can change the selected WorkerPool.
Existing prepared sessions and sandboxes can retain their original pool. To
remove a pool or change its bindings:

1. Finish or stop work that uses that pool.
2. Scale down the pool before removing it.
3. Apply the new worker configuration.
4. Start new sessions and sandboxes for the new bindings.
5. Check the worker Pods and Substrate capacity.

See the [chart deployment configuration](../../charts/briquettes/README.md#deployment-configuration)
for worker resource settings. Check worker capacity and individual runtime
resource limits separately.

Node affinity controls which nodes can run WorkerPool Pods. Check placement and
resource pressure after updates. For maintenance, scale down the chart-owned
pools. Follow the applicable maintenance procedure for other pools.

### Agent resource reconfiguration

Review rendered resource references before changing agent configuration. Finish
or stop affected work before you retire resources. Existing sessions retain their
prepared revision. Start new conversations to use changed Harness, template,
model, or tool bindings. See the [chart guide](../../charts/briquettes/README.md)
for configuration.
