# Response notifications and sandbox outcomes

Briquettes registers a response webhook on each expert request.

```text
POST /api/work-items/{id}/tasks/{taskId}/responses
```

The task ID in the URL is the Briquettes-owned `task_id`. Serve the route on the
internal HTTPS machine origin. kagent signs each delivery with a short-lived
controller JWT. Briquettes verifies the issuer, signature, lifetime, and exact
registered URL audience, then matches the signed provider task ID to the body
before handing the event to coordination.

Briquettes records the webhook as a Temporal Signal and matches its provider task
and session IDs to the accepted request. HTTP 204 acknowledges the event.
Duplicate deliveries of the same event are deduplicated. Distinct events, including repeated INPUT_REQUIRED questions followed by completion, each produce a notice with a distinct message ID.

The notice starts a turn in the owning foreman conversation and carries the
expert role and task ID. It directs the foreman to read available responses with
`br_get_expert_response` using that task ID. The same activity delivers dispatch
error notices. Busy-destination failures explain that the message was rejected
and can be retried when the conversation is available.
If the foreman is busy, Temporal retries with backoff using the same message
ID and body. Briquettes logs permanent delivery failures.

## Sandbox outcome messages

Sandbox preparation records `ready` or `failed` before Briquettes posts the outcome
into the foreman conversation.

Sandbox notification intent and accepted task/session references are private
workflow state. Busy and transient delivery failures retry while the work item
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


## Operator task subscriptions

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
