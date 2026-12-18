# Response notifications and sandbox outcomes

Briquettes registers a response webhook on each expert request.

```text
POST /api/work-items/{id}/delegations/{delegationId}/responses
```

The URL identifies the Briquettes `delegation_id`. Serve the route on the
internal HTTPS machine origin. kagent signs each delivery with a short-lived
controller JWT. Briquettes verifies the issuer, signature, lifetime, and exact
registered URL audience, then matches the signed provider task ID to the body
before handing the event to coordination.

For terminal and action-required updates, Briquettes stores the webhook body as
JSONB and queues `process_expert_response_event` in one PostgreSQL transaction
before returning HTTP 204. The job carries only the event UUID. Briquettes hashes
the JSON re-encoded by the HTTP handler with SHA-256 before JSONB storage.
Retries with the same delegation and hash share one event. Request headers
and original formatting are discarded.

The worker loads the event and retries if dispatch has yet to record the task.
It checks the session, provider task and open work item. It marks the event
processed and queues `notify_foreman` in one transaction. Closed items and
mismatched references settle without notification. Distinct questions and
completion updates each get a stable message ID derived from the event UUID.

The notice starts a turn in the owning foreman conversation and carries the
expert ID and delegation ID. It directs the foreman to read available responses with
`br_get_expert_response` using that delegation ID. The same worker delivers dispatch
error notices. Busy-destination failures explain that the message was rejected
and can be retried when the conversation is available.
If the foreman is busy, Briquettes retries with backoff using the same message
ID and body. Briquettes logs permanent delivery failures.

## Sandbox outcome messages

Sandbox preparation records `ready` or `failed` before Briquettes posts the outcome
into the foreman conversation.

Briquettes queues the notification in the same transaction as the sandbox outcome. Busy and transient delivery failures retry while the work item
remains open, starting at one second and doubling up to thirty seconds.
The same message ID permits deduplication of uncertain sends. Permanent
rejections stop delivery; completing the work item cancels pending retries. A notification failure leaves sandbox
readiness intact and is logged separately. `br_get_work_item()` remains the
recovery read.

See [contracts](workflow-contract.md) and
[storage/recovery](operations/storage-and-recovery.md).

The local-style `br_sandbox_*` file/shell calls return their own results in the
calling turn. They do not emit process-ready/completion messages or require
agent status polling. Sandbox preparation and expert response notices keep the
notification behavior described above.


## Browser task subscriptions

Clients call standard A2A `SubscribeToTask` through `POST /api/a2a`.
The response is SSE carrying JSON-RPC results with native `task`, `statusUpdate`
or `artifactUpdate` payloads. IDs, artifact append/replacement flags, status,
message parts and extension metadata remain available to any surface. Thought
parts and Briquettes-authored internal notice messages are omitted. The SDK owns
stream framing; Briquettes enables its 15-second idle keep-alives.

The initial task snapshot supplies canonical state. React applies status and
artifact events directly, coalesces workspace refreshes, and reads canonical
state before reconnecting with bounded backoff. Disconnection releases the
subscription, not the execution. Reconnect never repeats a send. Stream payloads
are not replay guarantees; use `GetTask` to reconcile a missed interval.

`CancelTask` is the separate standard operation for stopping a foreman task.
Whole-work-item cancellation continues through Briquettes's work-item API and its
coordinated cleanup path.

Briquettes still delivers sandbox and expert-response notices to the foreman. These
internal inputs are omitted from client task transcripts; structured work-item
state supplies sandbox and expert progress to the UI. Stream writes and flushes
have a ten-second deadline, cleared between writes so idle observations stay open.
