# Expert responses and sandbox outcomes

Expert messaging still uses explicit submission and response retrieval. Briquettes
does not register expert-completion webhooks or expose a callback endpoint.
Each send returns `response_id` after recording the accepted task. Its matching
read tool retrieves status and answer from kagent; the foreman polls pending
expert responses. Expert answers do not implicitly mutate a work item.

## Sandbox outcome messages

The foreman's `br_request_sandbox()` returns promptly while Temporal runs sandbox
creation and repository clone. Briquettes records `ready` or `failed` first, then
submits a short factual message into the existing owning foreman conversation.
The message starts a new foreman turn, which chooses the next action. It is not
a webhook, repository-supplied instruction, or a mandatory workflow stage.

Notification intent and accepted task/session references are private workflow
state. A proven-unaccepted/busy response permits a bounded retry using Temporal
timers. An uncertain send or lost activity result does not trigger an automatic
resend: message IDs are correlation, not a continuation deduplication guarantee.
A notification failure leaves sandbox readiness intact and is logged separately;
`br_get_work_item()` remains the recovery read. No new notification begins after
work-item completion, and active bounded operations settle before workflow closure.

The notification operation can support other triggers later, but this increment
uses it only for sandbox preparation. There is no general event bus, callback
receiver, automated expert-result delivery, or transcript archive.

Kagent remains authoritative for expert tasks and transcripts; Temporal retains
sandbox preparation state and references. See [contracts](workflow-contract.md)
and [storage/recovery](operations/storage-and-recovery.md).
