# Storage and recovery

Temporal is the only durable work-item store in this example. The workflow's state contains the public item and separate private execution mappings. Workflow input, callback Signals, and completed activity results in history allow the SDK to reconstruct state by replay. Briquettes does not maintain an application database, separate event projection, or local item cache.

`GET /api/work-items/{id}` queries that workflow. Queries also work after completion while history is retained. **Configure Temporal namespace retention for the desired visibility window.** After history expires, Briquettes has no durable application record to fall back to. Temporal history is not an indefinite document store; payload/history growth limits still apply. This first example has small text inputs and one researcher, with no attachments or Continue-As-New strategy.

A researcher result is first persisted as a completed fetch activity's result, then replayed into its existing delegation. A subsequent send activity delivers the updated item. If a worker restarts after recording the result, replay restores it before deciding what to send. Query results expose the item only; private Temporal/kagent references remain inside workflow execution state and operational logs.

Briquettes API instances all host workers on the same task queue. Any replica can accept a request or callback. Temporal dispatches workflow/activity tasks; no sticky application ownership or in-memory registry is required. HTTP shutdown cancels request contexts, drains the listener, stops the worker, and closes clients.

## First-cut limits

The workflow privately tracks a budget of five dispatched agent invocations per work item, including all foreman turns. Temporal replay reconstructs the counter alongside activity history, so a worker restart does not reset the allowance. There is no separate database or public budget field. Before a sixth send, coordination fails with `InvocationLimitExceeded`; the public item retains its latest state and is not automatically completed. The fifth invocation may complete normally. This does not add an overall timeout or bound calls made internally by kagent.

An external send can succeed while its response or activity completion is lost. Activity retry attempts are set to one; the example surfaces that technical failure instead of blindly sending the same turn again. This is **not** an exactly-once external-send guarantee. Duplicate callbacks for an earlier invocation do not reapply its result. A new foreman turn may deliberately return another delegation; that is a new invocation and consumes the same five-call budget. Automated reconciliation, technical-failure investigation, reruns, and repair commands are deferred.

Briquettes assumes exclusive orchestration of the foreman session. A foreman turn returns one decision; its delegated agent finishes before Briquettes sends the next item snapshot to the foreman. Losing a callback can leave the workflow waiting; there is no periodic poller in this cut.

A foreman `complete` result has no business-readiness gates. With one active invocation, there is no concurrent delegated task to wait for. Late callbacks are ignored rather than reopening the item. Technical errors fail workflow coordination; they do not become a worker-declared business-failure field. Inspect Temporal history and application logs for development diagnosis.

Compose stores its development Temporal SQLite file in the `temporal-data` volume. Removing that volume loses local work items. A persistent/production Temporal service and its backups are deployment concerns outside this repository. Old PostgreSQL/workspace/artifact stores have no migration into the replacement; this is a new example on a feature branch.
