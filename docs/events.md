# Expert responses and events

This first cut uses explicit message submission and response retrieval. Briquettes does not register a completion webhook or expose a callback endpoint.

Each dedicated expert send tool returns `response_id` after storing the accepted
session/task references. Its matching response-read tool reads current status
and the available answer from kagent. The foreman sees the answer as tool output
in its own conversation; each expert retains a separate continuing conversation.
The foreman polls pending responses using the matching read tool. There is no
notification or pushed message to restart an idle foreman turn.

Task state is not mirrored onto the work item. Kagent remains its source of
truth; the item retains references for routing, retrieval, and recovery.
Work-item changes occur only through explicit foreman commands, including
completion.

Future notifications could tell the foreman that a response is ready to retrieve
through the same read tool. Transcript event streaming and archival are
deferred. See [contracts](workflow-contract.md) and
[storage/recovery](operations/storage-and-recovery.md) for current behavior.
