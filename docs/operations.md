# Storage and recovery

Use this guide to recover a Briquettes deployment. See [How Briquettes
works](how-it-works.md) for storage responsibilities.

## Installation and backup

Use a dedicated PostgreSQL database. Use a direct or session-pooled connection
for the advisory locks. Give the database role permission to run migrations.

Helm runs `briquettes migrate` in init containers. A database advisory lock lets
one container run the Briquettes and River migrations at a time. A failed
migration prevents the new pod from starting. Check the `migrate` container
logs before you retry. For standalone execution, run `briquettes migrate` before
you start Briquettes. Docker Compose stores its database in `postgres-data`.

Use a rolling update only if existing database writers can use the new schema.
If you must stop the writers, back up the database before you migrate it. Start
the new application when the migration succeeds.

Back up the full database, including the job tables. Restrict access to backups.
Jobs and response events can contain message data.

To restore a backup:

1. Stop the API, workers, and catalogue controller.
2. Restore the full database.
3. Compare outstanding jobs with provider state.
4. Start the API and catalogue controller.
5. Monitor failed jobs and queue age.

A restore can lose confirmation of an external operation. Check unconfirmed
sends with the provider before you submit them again.

## Agent catalogue

Check the controller when Agent or sandbox template data is missing or old.
See the [chart guide](../charts/briquettes/README.md#catalogue-controller)
for installation and replica settings.

1. Check the catalogue Lease holder to find the active controller.
2. Check its logs for discovery, permission, and database errors.
3. Check the namespace, kind, and name of the missing resource.
4. For a missing prompt library, check the `kagent.dev/prompt-library=true` label.
5. Restart the controller if it needs a fresh resource list.

The controller compares stored catalogue entries with the synchronized caches
after a restart. Unchanged rows can keep an old `last_seen_at` value. Use the
Lease to check controller activity.

Check kagent for effective network access. An Agent can be Ready when
`EgressPoliciesApplied` is false. The catalogue retains prompt-library text
and direct AgentTemplate instructions. Restrict access to the database and its
backups.

### Repository catalogue

If repository discovery stops, check the `sync_repositories` River job. Briquettes
retains the last successful scan. Check installation access and the mounted
[GitHub installation token](../charts/briquettes/README.md#github-installation-token).

## Browser sessions

Briquettes stores browser sessions and OAuth challenges in the PostgreSQL
`sessions` table. Active sessions survive API replica changes and Briquettes
restarts. A restore can recover sessions that have not expired.

## Work item cancellation

Check provider state if Briquettes logs a cancellation failure. A provider outage
can leave a task active. Sandbox deletion proceeds independently of task
cancellation. See the [work item contract](workflow-contract.md#stored-record-completion-and-cancellation).

## Sandbox preparation

Briquettes retains the creation inputs and the clone process reference. If it has
the process reference, it can reconnect to observe the clone. If Briquettes cannot
confirm the clone start, it records uncertainty. Read the preparation result
through the associated conversation. See [sandbox outcome messages](events.md#sandbox-outcome-messages).

The deletion deadline starts at the first scheduled attempt and lasts two
minutes. Each attempt can take up to 30 seconds. The deadline survives worker
restarts. If Briquettes cannot confirm deletion before the deadline, the provider's
expiry removes the sandbox.

Set the installation's maximum sandbox TTL to at least 24 hours. Briquettes
requests that lifetime. Activity does not extend it. A saved preparation result
can remain after the sandbox expires.

## Local-style sandbox tools

If an observation ends, use the same command handle and last output offsets to
read again. If the command record is unavailable, inspect the repository state
before you try again. If you did not receive a handle, check the sandbox for
signs that the command started. See [file and command behavior](workflow-contract.md#file-and-command-behavior).

## Workspace recovery

Briquettes reads saved conversation links after an API restart. The browser stores
drafts on the current device. Recovery does not overwrite a newer draft.

If work item creation fails, read the error in the form. With the form still
open, select **Create work item** again with the same values. The form reuses
the original request ID. If you reloaded the page after an uncertain request,
check the work item list first.

| Message status | Action |
| --- | --- |
| **Sending…** | Wait for submission to finish. |
| **Queued**, **Working**, or a task outcome | Read the task state. |
| **Not sent** | Use **Edit message** or **Retry send**. |
| **Delivery unconfirmed** | Use **Check again** to read current history. |

Edit or retry only after a definite rejection. A retry uses the same message ID.
The workspace checks that ID to identify the message. **Check again** reads history
without sending the message again. Browser storage limits or a device change
can remove the recovery copy.

## Worker pool reconfiguration

Existing sandboxes and Agent sessions can retain their original WorkerPool.
Before you remove a pool or change its bindings:

1. Finish or stop work that uses the pool.
2. Scale down the pool.
3. Apply the new worker configuration.
4. Start new sessions and sandboxes that use the new bindings.
5. Check worker Pods and Substrate capacity.

Check worker capacity and runtime resource limits separately. Check Pod
placement and node resource pressure after changes to node affinity.

Review native resource references before you retire Agent configuration.
Existing sessions retain their prepared revision. Start new conversations to
use changed Harness, template, model, or tool bindings.
