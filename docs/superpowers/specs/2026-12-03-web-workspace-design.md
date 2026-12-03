# Briquettes web workspace

Status: approved by the user; native implementation in the current checkout on `feat/web-workspace`.

## Accepted implementation clarifications

The current implementation presents native A2A tasks through a conversation/message
API. This differed from the user's intended task terminology. Explicit tasks in the
public API, richer working feedback, and a chat-level Stop control are deferred
follow-up work; promoting tasks throughout the existing codebase remains separate.
Briquettes owns automatic
continuation/question correlation and durable cancellation intent, so other clients
need not reconstruct those mechanics. Latest windows account for the pinned
provider’s ascending pages. See the [verification record](../verification/2026-12-03-web-workspace.md)
for final decisions and limits.

## Intent

Give the operator a complete, focused surface for directing Briquettes and
understanding its work. The first frontend must feel considered and polished,
while every visible feature serves a real operation. Start and continue foreman
conversations, inspect their connected experts, follow current work, and cancel
work safely through Briquettes.

The user selected a fully integrated application, React with Vite, accessible and
responsive. All browser API traffic goes through Briquettes. Agent
interactions must use its A2A integration. Visual and interaction details below
are proposed design decisions, rather than preferences supplied by the user.

## Approaches

1. **Visual prototype:** fastest way to explore appearance, but cannot establish
   operational usefulness. The user explicitly chose full integration instead.
2. **Integrated React workspace and Briquettes API:** selected. Extend Briquettes's
   existing application and kagent boundaries, use official A2A operations, and
   deliver the frontend with Briquettes. This adds backend work but gives the user a
   coherent usable product.
3. **Browser connected directly to kagent:** would split the API surface and
   couple the frontend to provider configuration. Excluded by the user's
   requirement that APIs come from Briquettes.

## Experience

### Navigation and visual language

A compact workspace rail contains conversations, work, and a prominent new
conversation action. Search and status filters operate on real records. The
default entry shows recent foreman conversations and a clear path to starting
one, including conversations that have not created work items yet.

Use graphite surfaces, clear light text, a restrained violet accent, and
consistent colors with textual labels for agent identities and states. Strong
typographic hierarchy, carefully spaced content, subtle borders, and purposeful
motion provide polish. No stock imagery, decorative charts, fake telemetry,
invented timestamps, progress percentages, or seeded application records.

### Conversation workspace

New conversation opens a full workspace with a focused composer. The first send
creates the session, derives a short title from the request, and sends it to the
foreman. There is no naming modal or session creation merely from opening the page.
Uncertain delivery opens the created conversation with the draft and a warning.

The foreman conversation is the primary working surface. Its header identifies
the conversation and any associated work item. The transcript renders Markdown,
code, available artifacts, and inspectable tool activity with safe rendering.
Thought/reasoning parts are not displayed. Stable message identities prevent
duplicate content when reconnecting or refreshing.

A persistent composer supports multiline input and an explicit send action with
a discoverable keyboard shortcut. Preserve drafts across navigation and failed
sends. Distinguish sending, accepted, running, waiting for input, authentication
required, completed, failed, canceled, and an uncertain submission outcome.
Never automatically repeat an uncertain mutation.

A connected-conversations panel lists foreman, spec, implement, and review with
actual state and request counts when known. Selecting an expert opens its
transcript in the same workspace, retaining the owning conversation context.
Expert transcripts are read-only in this increment: the foreman remains the
operator's control surface and owns expert coordination. No fabricated expert
session is shown before one exists.

### Work view and swim lanes

Show retained work items with title, repository, actual lifecycle status, and
connected agents. Opening an item reveals description, sandbox summary,
completion summary when present, related conversations, and agent swim lanes.

The swim lanes are role-based: foreman, spec, implement, review. Each displays
the actual requests/tasks for that role with status, available timing, and
inspectable content. Lanes show parallel work and repeated handoffs without
inventing a required spec-to-implementation-to-review sequence. Unknown provider
state is shown as unavailable, rather than inferred as running or idle. Selecting
a request opens its conversation and relevant content.

The operator can return to the work item's foreman from every expert view.
Navigation is URL-addressable, survives reload, and supports browser back.

### Cancellation

Cancel work from an open item's header. An accessible confirmation dialog names
the item and explains that queued work and active requests in its connected
conversations will receive cancellation, while history remains available.

The API requests the existing workflow cancellation path, allowing Briquettes's
existing dispatch draining and conversation cleanup to run. Show cancellation
requested until retained state reports canceled; do not optimistically claim
provider execution has stopped. Retain the documented cleanup limitations.
Completed and canceled items have no active cancellation action.

## Responsive behavior and accessibility

Target WCAG 2.2 AA interaction and presentation requirements. Use semantic
landmarks, labeled controls, visible focus, sufficient contrast, accessible
dialogs with focus return, reduced-motion support, keyboard-operable tabs and
navigation, and status labels that do not depend on color. Announce meaningful
new responses and errors without repeatedly announcing the transcript.

At wide sizes, show navigation, transcript, and connected context together. At
tablet sizes, make context an explicitly opened panel. On narrow screens, show
one readable surface with navigation and context in accessible drawers. The
composer remains usable with the virtual keyboard. Long code blocks and swim
lanes scroll inside their own regions without causing page-wide overflow.

Empty, loading, failed, reconnecting, unavailable, and partially available states
are designed product states, with relevant retry actions and preserved context.
Background updates do not steal focus or scroll a transcript being read; offer
a new-message indicator when the reader is away from the end.

## Architecture and contracts

### Frontend

Add a TypeScript React/Vite application under `web/`. Use a small set of supported
libraries for routing, server-state lifecycle, accessible interactive primitives,
safe Markdown, and icons where they materially help. Pin package versions through
the lockfile. Generate frontend API types from the checked-in OpenAPI contract.
Keep browser state and domain presentation separate from transport code.

Vite proxies Briquettes API routes during development. Production assets are built
in the container build and served at the Briquettes origin; deep links receive the
application shell, while API and MCP paths retain their existing routing. Keep
frontend deployment in the existing repository and release path. This is a
repository application, not a separately hosted Sites deployment.

### Briquettes API and application service

Define new REST operations in `api/openapi.yaml` before implementation and
regenerate Go types, routing, and clients. Cover foreman conversation discovery
and creation, conversation/task reads, sending and continuing foreman messages,
live task observation, and work-item cancellation. Reads must support bounded
pagination where provider history can grow. Responses distinguish request
acceptance from task completion.

Add a cohesive conversation application service with a narrow provider interface.
HTTP handlers translate requests; the service validates and enforces conversation
scope; the kagent adapter owns provider protocol mapping. Generated wire types
and A2A protocol types stay outside domain/application models. Configuration
explicitly selects the foreman agent, with chart and local configuration updated.

Discover foreman conversations from the configured provider agent, including
those without work items. Expert reads are scoped through recorded work-item
relationships rather than exposing arbitrary provider sessions. Work-item links
come from existing retained state. Reuse provider history; do not add a second
transcript database or an in-memory conversation registry as a source of truth.

### A2A behavior

Use the official A2A client already integrated by Briquettes for message submission,
task reads/listing, task continuation, task subscription, and existing task
cancellation. Create/list provider sessions through the existing official session
client. Carry conversation and task identities explicitly and validate returned
identities at the boundary.

Expose task subscriptions as a bounded, cancelable Briquettes event stream suitable
for browser consumption. A disconnected browser stops observation, not accepted
agent work. Reconnection re-reads canonical task/history state before resuming
observation. Use supported subscriptions for live activity; bounded refreshes
discover newly created linked expert sessions and tasks. Keep errors and
unsupported streaming behavior explicit, with canonical reads for recovery.

Map native input-required and authentication-required states faithfully. A user
reply continues the appropriate nonterminal foreman task rather than silently
creating an unrelated task. Authentication-required explains the provider's
available information; this increment does not invent an authentication flow.

Honor provider timeline metadata where available. Bound pages, message sizes,
stream lifetime, and retained frontend history. No periodic full unbounded
transcript downloads. Handle Markdown and artifact URLs as untrusted content.

### Boundaries

No new workflow stages, automatic work-item creation, mandatory stage sequence,
expert direct-control surface, PR management dashboard, metrics dashboard,
sandbox editor, user-management system, or replacement agent execution engine.
Existing deferred authentication policy remains documented; the new UI does not
claim to establish an authorization boundary. No external deployment, cluster
changes, or live model calls are part of implementation verification.

## Verification and delivery

Exercise the conversation service and provider mapping with deterministic
fixtures, using official local A2A servers for protocol behavior. Test HTTP wire
validation and errors, continuation identities, history pagination, stream
cancellation/disconnect, reconnect reconciliation, and work-item cancellation.
Use the existing Temporal in-memory fixtures for coordination behavior.

Frontend checks cover the core operator journey, failed send/draft retention,
expert linkage, real statuses, cancellation confirmation, keyboard navigation,
and responsive layouts. Run automated accessibility checks on representative
states and inspect the rendered application at desktop and narrow widths.
Report separately what local tests establish and what requires deployed
kagent/Temporal acceptance.

Update README setup, architecture, workflow/API contracts, events/streaming
behavior, development verification, container build, CI, and chart configuration
where each owns the resulting behavior. Finish with a runnable application,
verification evidence, and any remaining live-service acceptance limits.

## Design references and review

- [A2A streaming and asynchronous operations](https://a2a-protocol.org/dev/topics/streaming-and-async/)
  informs subscription and reconnect behavior. Implementation signatures and
  capabilities must be verified against Briquettes's pinned SDK/provider sources,
  which were inspected during design; the evolving protocol site does not
  override those versions.
- [WCAG 2.2](https://www.w3.org/TR/WCAG22/), including
  [focus not obscured](https://www.w3.org/WAI/WCAG22/Understanding/focus-not-obscured-minimum)
  and [target size](https://www.w3.org/WAI/WCAG22/Understanding/target-size-minimum),
  informs composer, drawer, focus, and touch interaction decisions.
- [Linear's board interaction documentation](https://linear.app/docs/board-layout)
  supplies a reference for inspecting work without losing its surrounding view;
  the proposed role swim lanes remain specific to Briquettes's nonsequential model.

An independent builder review found no important unanswered planning questions.
