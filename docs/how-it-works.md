# How Briquettes works

An API submission starts one Temporal workflow and a new foreman session. The foreman returns one structured decision per turn: delegate an assignment or complete the work item. Briquettes validates, records, and applies that result. No workflow YAML or deterministic graph selects the next agent.

One application hosts the HTTP listener and Temporal worker. REST handlers and callbacks translate transport requests into application operations. The worker executes workflow tasks and network activities. Multiple application replicas may share the same task queue; request handlers do not own local item state.

## Ownership

The workflow owns the public work item: original request, frozen repository binding, status, delegations, structured results, and final summary. It also owns **separate private state** mapping Briquettes invocation IDs to kagent agent/session/task references. The public query and foreman context expose only application identities.

Temporal records workflow inputs, callback Signals, and activity results. Replaying them rebuilds state. There is no second database or projection to synchronize. The same workflow query supplies API reads while running and after closure within retention.

kagent owns agent execution, sessions, tools, and transcripts. Briquettes's client adapts that execution boundary; the application owns result instructions and validation. Agent identities, models, and tools are configured by the deployment. See [agent contracts](../README.md#agent-contract) for the boundary Briquettes expects.

## Coordination

1. Resolve the submitted logical repository name and freeze its URL and `main` base branch. Capture private configured agent references for that workflow.
2. Fetch the foreman and allowed worker cards once. Seed a new foreman session with the item and logical agent options.
3. Send the current input through an activity with immediate-return A2A semantics and a callback URL. Persist the returned task/session reference privately.
4. On callback, signal the workflow durably. Match both application and provider identities, then fetch the authoritative task through a separate activity. A callback is a notification, not the result.
5. Validate the foreman's structured decision. `delegate` creates an outstanding delegation with application IDs; a separate activity dispatches that assignment. `complete` records the final summary and closes the item without readiness gates.
6. Fetch and validate the researcher's completed report, then attach it to its existing delegation. The fetch activity's result is durable before a separate activity sends the updated item to the same foreman session.
7. Repeat, with one action per foreman turn and one active invocation at a time. The work item has a shared budget of five agent invocations, including all foreman turns.

Briquettes exclusively orchestrates its foreman conversation. External callers must not inject turns into that session. Old/duplicate callbacks are ignored; task/context mismatches cannot apply a result. Network/technical failures surface without automatic resubmission or agent diagnosis. See [storage and recovery](operations/storage-and-recovery.md).

There is no Briquettes MCP server or tool Update handler. Foreman and researcher results use the same generic kagent task-fetch boundary. Briquettes validates their application contracts using JSON Schema, strict decoding, and domain checks. Ordinary final JSON text or JSON data parts are accepted without requiring kagent template output schemas or schema metadata.

## Diagrams

The approved design owns these diagrams, rather than maintaining duplicate versions here:

- [Deployment and responsibilities](superpowers/specs/2026-11-14-kagent-foreman-design.md#responsibilities-and-deployment)
- [Public item and private workflow state](superpowers/specs/2026-11-14-kagent-foreman-design.md#public-work-item-versus-private-workflow-state)
- [Work-item lifecycle](superpowers/specs/2026-11-14-kagent-foreman-design.md#work-item-lifecycle)
- [Assignment lifecycle](superpowers/specs/2026-11-14-kagent-foreman-design.md#assignment-lifecycle)
- [End-to-end sequence](superpowers/specs/2026-11-14-kagent-foreman-design.md#successful-end-to-end-sequence)
- [One-action coordination lifecycle and invocation budget](superpowers/specs/2026-11-14-kagent-foreman-design.md#foreman-delivery-and-invocation-budget)

The first acceptance example uses one researcher and sequential delegation. Parallel assignments are deferred. Authentication, frontend tabs, Git operations, approvals, technical recovery, and document integrations are deferred.
