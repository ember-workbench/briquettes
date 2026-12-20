# Identify Agents by their kagent resource UID

GitOps team definitions address Agents by deployed name. Recreating an Agent
can reuse that name while an existing Work item still has an Expert waiting
for its first Conversation. Use the kagent resource UID as the Agent ID so
the frozen membership in [ADR 0003](0003-freeze-team-assignments-on-work-items.md)
survives name reuse. A session Actor identifies the caller for attribution
and remains separate from the Agent.

## Why use a controller

A scheduled SDK scan repeats every page after an isolated failure. As more
resources join the catalogue a broken descriptive link could also prevent
new assignments. Use Kubernetes informers and the standard rate-limited
controller queue to reconcile current state independently by resource.
This couples one adapter to kagent resource types and requires namespace
permissions. Isolate both in a dedicated controller pod with Lease election.
Keep runtime preparation, readiness decisions and discovery with kagent.

## Consequences

Following [ADR 0004](0004-organize-domain-packages-by-aggregate.md),
`internal/agents` owns catalogue synchronization. Work items own the frozen
assignments and resolve deployed names through a narrow query in the
reservation transaction.

Archive a missing Agent after confirmed absence in the synchronized
cache. Recheck persisted active names on startup to catch offline deletions.
Restore an archived Agent only when its UID returns. A relist may replay
unchanged data. Publish changes atomically per key, skipping unchanged rows.
Allow descriptive links to resolve later while retaining their declared
names. A failed write retries independently of other keys.

Resolve each configured name to an active Agent when reserving a Work item.
Each Expert assignment references that Agent by foreign key. New reservations
depend on a populated catalogue. Existing assignments keep their original
references through archival and replacement.

kagent accepts a namespace and name when creating a session. Verify the
returned Agent UID against the assignment before binding the Conversation
or sending work, and retain the prepared revision. Reject a mismatch.
Record readiness for diagnostics and leave execution eligibility to kagent,
which can use a previous successful revision after a failed update.

See the [catalogue interview record](../../.scratch/agent-catalogue/spec.md)
for resource coverage and the [implementation design](../../.scratch/agent-catalogue/design.md)
for schema, CQRS and controller details.
