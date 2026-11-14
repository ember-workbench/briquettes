# Agent completion callbacks

Briquettes registers a per-invocation push callback on every A2A send:

```text
POST /api/work-items/{work_item_id}/callbacks/{invocation_id}
```

These URL identities belong to Briquettes. kagent's A2A `statusUpdate` carries its task/context references; Briquettes decodes it with the A2A SDK and forwards an internal notification to the owning workflow. HTTP 204 means Temporal accepted the notification, **not** that a report was validated. Malformed/non-status notifications return 400, unknown items return 404, and unavailable coordination returns 503. Bodies are bounded to 1 MiB.

```json
{
  "statusUpdate": {
    "taskId":"<provider task>",
    "contextId":"<provider session>",
    "status":{"state":"TASK_STATE_COMPLETED"}
  }
}
```

The callback's status is only a hint. Workflow state matches its invocation/task/context identities before an activity fetches the actual task. A notification received before the send activity returns is retained until that task reference is known. Completed invocations ignore duplicates; a late callback to a closed work item is acknowledged and ignored. A mismatched reference cannot attach a report to another delegation.

A fetched structured result is recorded through activity completion before the workflow interprets it. A foreman result either creates a delegation or completes the item. A researcher report updates its existing delegation, then a separate send activity delivers the latest item to the foreman. Only one invocation is active at a time. The kagent client handles generic task/result transport; the workflow selects the appropriate application contract.

There is no independent event bus, transcript archive, database projection, or polling loop. kagent retains its own conversations. A missing callback can leave the example waiting: recovery/reconciliation is deferred, and uncertain external sends are not automatically repeated.

kagent's default push policy rejects HTTP and private-network destinations. Internal development routes require the external Helm values `config.push.allowHttp: true` (HTTP) and `config.push.allowPrivateNetworks: true` (private/loopback addresses). See [Briquettes's agent contract](../README.md#agent-contract); these are kagent deployment settings, not Briquettes auth settings.

REST and callbacks are unauthenticated in this first example. Deploy only on a trusted development network. Issuer trust and injected identity remain later work. See [sequence/state diagrams](superpowers/specs/2026-11-14-kagent-foreman-design.md).
