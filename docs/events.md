# Response notifications and sandbox outcomes

Briquettes registers a response webhook on each expert request.

```text
POST /api/work-items/{id}/requests/{requestId}/responses
```

The request ID in the URL is the Briquettes-owned `request_id`. Keep the webhook
route on the network shared by kagent and Briquettes.

Briquettes records the webhook as a Temporal Signal and matches its provider task
and session IDs to the accepted request. HTTP 204 acknowledges the event.
Duplicate deliveries of the same event are deduplicated. Distinct events, including repeated INPUT_REQUIRED questions followed by completion, each produce a notice with a distinct message ID.

The notice starts a turn in the owning foreman conversation and carries the
expert role and request ID. The same activity delivers dispatch error notices. Busy-destination failures include an explicit explanation that the message was not accepted and can be retried when the conversation is available.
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
