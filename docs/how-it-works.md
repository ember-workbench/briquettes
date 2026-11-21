# How Briquettes works

The foreman owns one work item in one conversation. It creates the item before
consulting experts, sends the context each expert needs, retrieves the answer,
and explicitly completes the item when the goal is satisfied.

## Ownership and tools

One HTTP process hosts native MCP, generated read-only REST routes, and a
Temporal worker. Transports translate requests; application services own
operations; activities perform expert dispatch I/O. Replicas share a Temporal
task queue.

The `workitems` package owns ticket fields, ownership, conversation references,
attribution, and completion. `experts` owns shared message/response contracts
and the five role identifiers. The kagent adapter owns A2A conversion and
final-answer extraction. Provider protocol types stay outside application
contracts.

The foreman has creation, discovery, read, messaging, response retrieval,
sandbox request, and completion tools. Experts receive the foreman's message
and can inspect or change a prepared sandbox using file/process tools. Briquettes
resolves the sandbox from their recorded expert sessions. The foreman directs
work and coordination; concurrent access is permitted without writer locks.
Repository context remains attached to the item; preparation clones it when
requested, rather than injecting its contents into every message. There is no
mandatory expert stage order, automatic PR creation, or merge operation.

Canonical identities live in [config/agents](../config/agents/). Homelab
installs revision-recorded copies, binds tools, and configures models and
harnesses. Kagent pins the prepared identity for a conversation; incompatible
tool changes require fresh conversations. Models reuse the shared kagent
ModelConfig objects, while harnesses and other namespace-local references stay
under briquettes.

## Durable coordination

Creation derives the caller's session from the incoming JWT actor name inside
the identity adapter. Briquettes records the foreman's actor/session
binding and freezes the configured repository and all five expert bindings. The
item ID derives from the owning session, so equal creation retries resolve the
same item. Conflicting fields fail. A new foreman conversation is needed for a
different work item.

Each dedicated expert send tool resolves the caller's item and submits a
workflow Update. The item workflow sends the supplied message through an
activity, requests immediate acceptance, and records the returned session/task
references before the Update returns `response_id`. This value is the accepted
task's native ID; no extra identifier translation is introduced. Briquettes explicitly creates and records the expert conversation before its first
message can execute sandbox tools; subsequent messages reuse it. A
workflow mutex protects session creation against overlapping updates. Kagent
serializes active work within each session; different experts can use separate
sessions concurrently.

Each matching response-read tool resolves the selected recorded reference and
reads its current state directly from kagent using the same frozen agent binding
as dispatch. It rejects handles absent from that expert on the caller's item;
native task IDs may overlap across different expert agents. It returns status
and the selected task's available answer as tool output. Answers can be ordinary
text; they are information for the foreman and never implicit ticket mutations.
Reading an old response does not retrieve the latest answer from the whole
session.

Kagent owns task status, answers, and transcripts. Work-item state contains one
foreman binding and an `experts` map, with each expert's session and task
references grouped together. It contains no transcript copies or mirrored task
statuses. Temporal necessarily records dispatch inputs and activity/update
results in its execution history; these are separate from the public work-item
record.

The MCP read and completion tools resolve the caller's item from its conversation,
without accepting an item ID. Briquettes verifies the recorded foreman actor and
session in the application service, and the workflow independently checks
completion ownership. The list tool and ID-based REST detail reads remain global.

Completion records a summary and caller, marks the item completed, and closes
its workflow after accepted handlers finish. Equal completion summaries return
retained state; conflicting summaries fail. Expert task completion never closes
the item.

## Discovery and recovery boundaries

REST and MCP collection reads return all retained work items. Backend visibility
paging is internal and eventually consistent; exact reads work after creation.
There are no public filters or cursors and no REST creation endpoint.

All MCP operations require decodable caller/session identity. Signature, issuer,
audience, expiry verification and caller-role authorization remain deferred.
Dedicated tool allowlists determine exposure. No raw JWT is retained or logged.

The foreman polls pending responses using the matching read tool. There are no
completion callbacks, automated foreman continuation messages, or background
pollers in this first cut. Direct kagent UI transcripts remain in kagent;
Briquettes records only its tool operations and associated references. See
[contracts](workflow-contract.md), [events](events.md), and
[storage/recovery](operations/storage-and-recovery.md).

## Shared sandbox

Repository configuration optionally selects a sandbox template. Its binding is
frozen privately when the work item is created. Creating an item never creates
a sandbox. The foreman's argument-free `br_request_sandbox` tool submits the
`request_sandbox` Update, which records preparation and returns while a workflow coroutine creates the sandbox, starts
Git clone inside it, and observes that process to completion. Public work-item
state exposes only status, expiration and bounded failure; provider references
remain private Temporal state.

The existing worker hosts separate preparation activities using the official
kagent sandbox API. The application root owns both API and gateway connections.
Creation retries reuse one request identity; uncertain process starts do not
retry. After recording readiness/failure, a bounded notification activity sends
into the existing foreman session using A2A. This is direct continuation, not a
webhook receiver or a general event system.

Expert sandbox routing reuses retained-item discovery, matching the unique
recorded expert session. It fails closed on absent/ambiguous membership or a
completed item. This prototype scans retained items and inherits eventual
visibility; a newly invisible association can yield temporary unavailability.
File/process operations additionally check live sandbox readiness and expiration.
No default/global sandbox is selected. These checks organize access under the
existing reported-identity model; JWT verification remains deferred.

The sandbox's own egress and Git proxy credentials bound its external authority;
expert integrations stay in their sessions. Initial shared-gateway-origin egress
also permits other paths on that origin; it is not Git-only isolation.
