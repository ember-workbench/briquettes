# How Briquettes works

An API submission starts one Temporal workflow and a new foreman session. The foreman returns one structured decision per turn: delegate an assignment or complete the work item. Briquettes validates, records, and applies that result. No workflow YAML or deterministic graph selects the next agent.

One application hosts the HTTP listener and Temporal worker. REST handlers and callbacks translate transport requests into application operations. The worker executes workflow tasks and network activities. Multiple application replicas may share the same task queue; request handlers do not own local item state.

## Ownership

The workflow owns the public work item: original request, frozen repository binding, status, delegations, structured results, and final summary. It also owns **separate private state** mapping Briquettes invocation IDs to kagent agent/session/task references. The public query and foreman context expose only application identities.

Temporal records workflow inputs, callback Signals, and activity results. Replaying them rebuilds state. There is no second database or projection to synchronize. The same workflow query supplies API reads while running and after closure within retention.

kagent owns agent execution, sessions, tools, and transcripts. Briquettes supplies result-format instructions and owns application result validation. Agent manifests and model/tool configuration belong to the homelab repository. Briquettes uses kagent's official `GatewayClientSet.A2A.ForAgent` for execution. Agent Card discovery uses the upstream A2A HTTP resolver because the pinned gRPC converter rejects kagent's empty card skills list. See the [implementation compatibility note](research/2026-11-14-kagent-a2a-observation.md#implementation-compatibility-note).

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

## Follow-up discussion: not implemented

The first live model-backed example completed successfully: foreman delegation,
researcher report, and completion in the same foreman conversation, across three
invocations. Both agents reported that their inputs and output contracts were
clear and sufficient. The researcher required no tools. The existing
orchestrator also created and completed a Trollee issue because its standing
system instructions required tracking, despite the work item's request to avoid
external writes. A successful coordination loop does not imply that agent-side
effects matched every requested boundary; agent identity instructions matter.

The following points record discussion, not authorization to implement a broader
system:

- Work items should eventually track references to lasting outputs such as
  tickets, commits, pull requests, and documents. The referenced content remains
  in its owning system. Structured artifact fields do not exist yet; currently
  links can only appear in delegation result summaries or the final summary.
  Tool activity belongs in execution output; it should not automatically become
  a work-item artifact. Agent-reported references were the proposed starting point.
- Troubleshooting may end with findings, actionable tickets, or a pull request,
  depending on the goal and authorization. Completing triage need not mean
  implementing all discovered fixes. Mandatory Trollee tracking is an agent
  policy, not an intrinsic Briquettes requirement.
- A possible frontend reuses the old dashboard's useful display components:
  work items in the sidebar, a combined chronological agent feed with explicit
  handoffs and agent labels, and filters for agents/tool details. Separate tabs
  remain optional. No frontend restoration has been implemented or approved.
- That feed would read retained output and subscribe to live A2A updates through
  Briquettes. Browser requests would use application identities; provider mappings
  remain private. Viewing or reconnecting must not resubmit agent work. Streaming
  is observation, separate from the webhooks driving Temporal coordination.
  Work-item listing and output endpoints are not implemented. Retained private
  mappings for historical invocations would also be needed.
- Repository-specific process discovery is unresolved. The foreman may inspect
  the repo or delegate discovery of instructions, stories, and completion rules.
  A specialized foreman per repo has not been selected as a requirement.

Agent references are explicit namespace/name pairs in Briquettes's configuration;
Briquettes's own Kubernetes namespace does not determine agent selection. The live
example used existing agents in the kagent namespace; the checked-in example
configuration is not a statement that agents already exist in briquettes.

Separate submissions start independent workflows and foreman sessions. Briquettes
has no application-level cap on concurrent work items; each item executes agent
invocations sequentially. The five-invocation limit is per item. kagent briquettes
capacity can constrain execution, but briquettes count alone does not establish a
one-task-per-briquettes concurrency limit.

Keep subsequent changes small and reviewable. Preserve the simple result-driven
contract and cheap default tests; do not treat these follow-up ideas as an
implementation plan or add a scheduler, output database, or tool-based delegation
without further agreement.
