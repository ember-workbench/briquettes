# Expert communication

Extend the proven foreman-to-triage conversation pattern to researcher, spec,
implement, and review. This is a communication milestone: the new agents can
respond to supplied context, ask questions through the foreman, and continue
their own conversations. Their names do not grant repository or execution tools.

## Agreed scope

- Retain the existing foreman and triage agents.
- Add initial Briquettes identities for researcher, spec, implement, and
  review in `config/agents/`.
- Update the foreman's identity to explain each expert's responsibility and when
  to consult it. The foreman remains the user's communicator and work-item owner.
- Give the foreman a dedicated message and response-read tool pair for each new
  expert, with the same arguments and results as the triage pair.
- Retain foreman polling. Do not restore pushed responses or introduce a
  background notification mechanism.

## Approaches

The selected approach is dedicated persona tools over shared internal messaging
behavior. It extends the existing interface and lets tool descriptions explain
each expert's purpose without duplicating workflow logic.

A generic tool accepting an expert name would reduce the tool count but change
the established agent-facing interface. Separate workflow implementations per
persona would duplicate session routing and recovery behavior. Neither is needed
for this extension.

## Identities

| Expert | Responsibility in this milestone |
| --- | --- |
| Triage | Assess the supplied request and evidence; identify uncertainty and useful next steps. |
| Researcher | Answer bounded questions; distinguish supplied evidence from assumptions and identify missing sources. |
| Spec | Clarify requirements and propose specifications from supplied context; relay questions through the foreman. |
| Implement | Reason about implementation requests and propose changes or steps from supplied context. |
| Review | Evaluate supplied changes, requirements, or proposals and report findings and uncertainty. |

Adapt the available Warp role prompts, retaining applicable license notices.
Author the researcher identity for Briquettes; our saved five-agent example
does not contain a researcher prompt. Do not import Warp's newer lifecycle-worker
arrangement or copy instructions requiring unavailable integrations.

Every expert should provide a useful answer to each message, preserve context on
follow-ups, and request missing information through the foreman. None should
claim to have inspected a repository, changed code, run checks, or accessed live
sources without supplied evidence or actual capabilities. Experts receive no
Briquettes work-item or peer-messaging tools.

## Messaging contract

| Expert | Send tool | Read tool |
| --- | --- | --- |
| Triage | `br_send_triage_message` | `br_get_triage_response` |
| Researcher | `br_send_research_message` | `br_get_research_response` |
| Spec | `br_send_spec_message` | `br_get_spec_response` |
| Implement | `br_send_implement_message` | `br_get_implement_response` |
| Review | `br_send_review_message` | `br_get_review_response` |

Send accepts `message` and returns `response_id` after acceptance and durable
recording. Read accepts `response_id` and returns normalized `status` and the
available free-form `response`. Preserve the existing statuses and limits.

One continuing session belongs to each expert on each work item. Follow-ups reuse
that expert's session; different experts do not share sessions. A response read
must belong to the selected expert on the caller's work item and retrieve the
exact recorded task, including after later messages or application reconstruction.

The foreman creates its work item before messaging, sends all relevant context,
polls the matching read tool while a response is pending, and interprets the
answer before deciding what to do next. No fixed stage order is imposed. Expert
answers never implicitly mutate or complete the work item.

## Internal changes and deployment

Replace triage-specific internal contracts with shared expert messaging contracts
and explicit role identifiers. Keep the dedicated external tools. Extend validated
configuration to bind all five experts, and freeze those bindings at item creation
for both sends and response reads. Preserve grouped expert session/task references,
attribution, single-attempt sends, and the existing protection against overlapping
first-session creation and completion.

Keep provider protocol behavior in the kagent adapter. No additional public REST
fields or endpoints are proposed. Do not add compatibility modes for superseded
configuration or workflow inputs.

Runnable integration also requires matching homelab agent definitions, prompt
copies, and foreman tool allowlists. Reuse its established model/harness and
revision-pinning conventions. Inspect that checkout before planning deployment
edits; this document does not authorize a cluster deployment. Start fresh
conversations for changed prepared identities and tools.

## Verification and exclusions

Use the existing MCP/A2A and Temporal in-memory fixtures to establish all five
routes, distinct expert sessions, follow-up reuse, wrong-expert response rejection,
selected old-response reads, frozen bindings, and the existing work-item guards.
Default verification must require no models, cluster, or external services.
Update README and the existing architecture, contract, event, and recovery guides.

Repository access, workspace provisioning, code execution, external integrations,
artifact storage, approval gates, lifecycle-worker consolidation, JWT hardening,
uncertain-send reconciliation, and push delivery remain outside this ticket.

The implementer may choose internal package/file organization and test factoring.
The result should remain a focused extension of the current conversation pattern.
