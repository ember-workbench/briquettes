# Response notifications and sandbox outcomes

Briquettes registers a response webhook for each expert request.

```text
POST /api/work-items/{id}/delegations/{delegationId}/responses
```

The URL contains Briquettes's `delegation_id`. Serve this route on the internal
HTTPS machine origin.
kagent signs each delivery with a controller JWT that has a short lifetime.
Briquettes verifies the issuer, signature, lifetime, and audience.
The audience must match the registered URL exactly.
Briquettes also checks that the signed provider task ID matches the body.

For terminal updates and requests for input or authentication, Briquettes does these
operations in one PostgreSQL transaction:

1. Store the webhook body as JSONB.
2. Queue `process_expert_response_event` with only the event UUID.

Briquettes returns HTTP 204 after it records a new event. It also returns HTTP 204
for duplicates, non-terminal progress updates, and callbacks for closed or missing
work items. The HTTP handler encodes the JSON again. Briquettes calculates its SHA-256
hash before JSONB storage. Retries with the same delegation and hash share one
event. Briquettes discards the request headers and original formatting.

The worker reads the event. If dispatch has not recorded the task, the worker
tries again later. The worker checks the session, provider task, and work item.
It marks the event as processed and queues `notify_foreman` in one transaction.
If the item is closed or the references do not match, the worker sends no notice.
Each different question or completion update has a stable message ID from the
event UUID.

The notice starts a turn in the Foreman conversation. It includes the expert ID
and delegation ID. It tells the Foreman to use `br_get_expert_response` with that
ID. See [Messaging and responses](workflow-contract.md#messaging-and-responses).

The same worker sends notices of dispatch failure. If the destination was busy,
the notice explains that the destination rejected the message. The Foreman can
send the message again when the conversation is available.
If the Foreman is busy, Briquettes waits and tries delivery again with the same
message ID and body. Briquettes logs permanent delivery failures.

## Sandbox outcome messages

Briquettes records the result of sandbox preparation and queues a notice in one
transaction. The notice tells the Foreman if preparation succeeded or failed.

If the Foreman is busy or a temporary delivery error occurs, Briquettes tries again
while the work item is open. The retry delay increases with elapsed time up to 30 seconds. Briquettes uses
the same message ID so the provider can identify repeated deliveries. A permanent rejection or work item closure stops the retries.
Delivery failure does not change the preparation result. Briquettes logs the failure
separately. Use `br_get_work_item` to read the recorded result.

Sandbox file and command tools return results in the calling turn. They send no
additional start or completion notices. See the
[sandbox tool contract](workflow-contract.md#sandbox-preparation-and-tools).

## Browser task subscriptions

Clients call A2A `SubscribeToTask` through `POST /api/a2a`. The response is a
server-sent event (SSE) stream of JSON-RPC results. The results contain native
`task`, `statusUpdate`, or `artifactUpdate` payloads. Clients receive IDs, artifact
append and replacement flags, status, message parts, and extension metadata.
Briquettes excludes thought parts and internal notices from the stream. The SDK
formats the stream and sends a keep-alive every 15 seconds when it is idle.

The first task snapshot gives the current state. The client can apply status and
artifact updates directly. When a connection ends, Briquettes releases the
subscription. Execution continues. Use `GetTask` to read the current state before
you reconnect. The stream gives no guarantee that it will replay missed events.
Do not send the message again to recover a subscription.

Briquettes limits each stream write and flush to ten seconds. It clears the deadline
between writes so an idle subscription can stay open.
