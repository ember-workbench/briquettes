# Workflow cancellation

Canceling a work-item workflow in Temporal marks its retained item `canceled`
and requests cancellation of all active agent tasks in its recorded foreman and
expert sessions. Normal completion stays unchanged. Direct work-item cancellation
is deferred. Temporal termination bypasses workflow cleanup.

## Approach

The workflow owns cancellation and uses a disconnected context for bounded
cleanup while preserving a Canceled result. It stops queued work and waits for
in-flight expert and notice sends to settle before sweeping sessions. The
existing session references are durable workflow state; no separate registry of
all notification task IDs is needed.

For each distinct session, call kagent's session-routed A2A ListTasks, following
pagination without transcripts or artifacts. Cancel each nonterminal task with
CancelTask, validating task/conversation identity. Completed tasks and session
history remain intact. Session cleanup activities run concurrently and have
bounded retries; individual task failures do not skip other tasks or sessions.
Failures are recorded in logs/activity history while the workflow remains
Canceled. The item status describes cancellation of coordination, not proof that
an unavailable provider has stopped. External actors can still start new work
in a session after the sweep; this operation is not a permanent session lock.

Add canceled to the domain and generated OpenAPI response model. Queries retain
canceled items; they cannot accept messages, completion or sandbox access.

## Verification

Temporal in-memory tests cover retained state, all sessions including foreman,
deduplication, bounded retries, failure isolation, queued dispatches, and
cancellation during expert/notice acceptance. Local A2A fixtures cover pagination,
terminal tasks, identity validation, partial failure, and completion racing with
cancellation. Run default Go checks and reproducible transport generation.
Live kagent tool termination remains a separate provider verification.
