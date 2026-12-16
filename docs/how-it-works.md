# How Briquettes works

The foreman owns one work item in one conversation. It creates the item before
consulting experts, sends the context each expert needs, retrieves their results,
and explicitly completes the item when its delivery criteria are satisfied.
Repository and user instructions define artifact versioning and delivery. Code
changes default to a PR when neither specifies another path. Supporting specs
and documents are written when the repository defines their versioning process
or the user requests them; otherwise experts return findings in their responses.

Spec and implement commit and publish their assigned changes and create or update
one shared draft PR when PR delivery applies. A specification draft can open it;
implementation continues on the same work branch and PR. Experts maintain the
title, description, work-item marker and verification evidence, preserving user
content. They return repository, branch/base, commit, publication confirmation,
PR reference/readiness or non-PR outcome, and pending decisions to foreman.
Foreman carries these references and response-only findings between assignments.

The shared workspace and Git history are the working source for changes and
review. GitHub tools serve delivery, explicit feedback/CI investigations, readiness
and merge confirmation rather than progress polling. Foreman owns user checkpoints,
review routing and marking the PR ready after decisions, checks and corrections.
A draft PR does not authorize dependent implementation. PR delivery leaves the
work item open until merge is confirmed, allowing CI failures and revisions to
continue in the same session. Non-PR workflows follow their stated delivery and
completion criteria. Separate publication approval is unnecessary within the
assignment; explicit user restrictions apply, and merging belongs to the user.

## Deployment resources

The chart owns named WorkerPools and assigns agent Harnesses without explicit Substrate settings to one selected
pool and the standalone SandboxTemplate to another. A consumer may assign both
groups to the same chart-owned pool. Substrate creates the worker Deployments
and Pods; Briquettes does not create Kubernetes Pods. Briquettes's own Deployment is
configured independently. GitHub remains part of Briquettes's product
contract; repository URLs, credentials references, node placement and budgets
are installation values. See the [chart guide](../charts/briquettes/README.md#deployment-configuration).

## Operator workspace and client boundary

Browser operators sign in through the organization-owned GitHub App. Briquettes
checks direct membership in the configured team and issues a signed session
cookie with an absolute expiry. The shared workspace uses GitHub user identity
for operator action logs. Operators can see their GitHub handle and sign out
from Account at the bottom of the desktop sidebar. On mobile, the handle and
sign-out action are visible at the bottom of the navigation drawer. Browser
authentication also covers REST, A2A, and task streams. Expiry ends observation
and the task continues independently.

Briquettes uses JWX to sign its login challenge and session cookies and to verify
agent and webhook tokens against each provider's published signing keys.
Machine tokens allow up to 30 seconds of clock skew. Browser cookies use their
exact expiry.

An external issuer such as External Secrets Operator can mint and refresh
installation tokens in the egress Secret. The gateway injects the raw token for
GitHub MCP and the derived Basic Authorization header for sandbox Git. Neither
Briquettes nor the agent or sandbox runtime receives these credentials. Repository
bindings remain deployment configuration; GitHub repository discovery and webhook
ingestion are not implemented.

`web/` is an Ember/TypeScript application using `.gts` templates, Joinery controls
and primitives, and the Embroider/Vite build. Briquettes serves its built
assets and known application deep links at the same origin as `/api`. Work-item
list/detail pages use `/work-items` and `/work-items/{id}`. Vite’s
local development proxy preserves that API boundary. The production container
has no Node runtime and builds the frontend in a separate stage.

The conversation service owns optional workspace views and mandatory context
scope checks. The A2A endpoint at `/api/a2a` uses generated HTTP routing and the
pinned SDK's JSON-RPC binding. The kagent task gateway translates provider routing
and enforces the same scope policy on sends, reads, subscriptions and task
cancellation. Session creation/discovery stays in the provider integration.
Ember, mobile, CLI and agent surfaces use messages, tasks and context IDs; no
provider credentials or Temporal dependency enter a client.

Configured foreman provenance scopes contexts, including those without work
items. Retained expert membership takes precedence over changed configuration;
operators may inspect experts but may send/cancel only foreman tasks. Both
operator authentication and context scope apply. Expert bindings remain frozen
at work creation.

Provider task history remains authoritative for executions. Standard subscriptions
carry native status/artifact payloads with thought parts excluded. Ember presents
them as transcript entries, while optional bounded workspace views provide history,
truncation notices and normalized tool labels. A disconnected subscription stops
observation, not execution. `returnImmediately` controls whether a send waits for
completion/input; expert coordination remains durably queued and asynchronous.
Briquettes-owned expert task IDs still map privately to provider execution references.
The Ember router renders each page through the workspace outlet. The parent
conversation route owns the session for its context ID and work-item query
parameter. Switching conversations keeps the surrounding view mounted and
replaces the session and its transcript state. The active child route determines
which task the session reads and focuses. Closing the turn releases that read.

Browser state owns presentation, drafts and cached reads. The `reads` Ember
service owns Query Core observers with scoped cache keys, opaque history cursors,
a ten-window cap, and background refresh. It records accepted tasks on the latest
page for the current scope and applies live task updates across cached scopes.
The session reconciles deliveries and updates active subscriptions when its
reads change. Live task events update both the conversation history and the
selected turn. A workspace read still reporting a nonterminal state cannot
replace a confirmed terminal task. Each task subscription checks A2A identity,
coalesces refreshes during execution, refreshes promptly on completion or a pause,
and reads canonical state before reconnecting. The session cancels subscriptions
on route exit or scope change.
The app-wide `delivery` service retains message identity and controls retry
eligibility across navigation. Operators can check uncertain sends without
repeating them. REST operations and wire types in `web/app/api/generated` come
from `api/openapi.yaml`. Briquettes generates the Go contract separately. The app
retains its native POST SSE transport and task projection. Joinery’s Message
Scroller owns edge observation, following streamed content, jump commands and
preserving the reading position when history is prepended. Briquettes owns grouping,
tool activity, unread identity and focus on the turn selected by the Ember route.
Older transcript rows defer offscreen layout. The newest turns and the task
opened by a link use their actual heights to stabilize the opening scroll
position. The sidebar highlights the owning foreman conversation while viewing
a linked expert. Question forms use Joinery RadioGroup/Checkbox primitives and
Formwright's POJO validation/submission lifecycle. Briquettes retains all-visible
questions, single-choice/free-text mutual exclusion, correlated answer wire
identity and uncertainty warnings; failed submits do not reset the draft.

The team panel, work cards, and swim lanes use the foreman and expert entries
from the work item. Experts appear as pending when a request is recorded and
link to their conversations once the work item contains the session ID. Swim
lanes visualize parallel requests across those conversations. Work
cancellation records durable intent in the workflow, then uses its existing
provider cleanup and cancellation result. External Temporal Cancel remains
supported. API acknowledgment and settled cleanup remain distinct.

## Ownership and tools

One HTTP process hosts native MCP, generated read-only REST routes, and a
Temporal worker. Transports translate requests; application services own
operations; activities perform expert dispatch I/O. Replicas share a Temporal
task queue.

The `workitems` package owns ticket fields, ownership, conversation references,
attribution, and completion. `experts` owns shared message/response contracts
and the expert role identifiers. The kagent adapter owns A2A conversion and
final-answer extraction. Provider protocol types stay outside application
contracts.

The foreman has creation, discovery, read, messaging, response retrieval,
sandbox request, and completion tools. Experts receive the foreman's message.
The foreman and Platform can check sandbox status and read, list, or search
files. Spec, Implement, and Review can also change files and run commands.
Briquettes resolves the sandbox from the recorded conversation. Concurrent access
is permitted without writer locks.
Repository context remains attached to the item; preparation clones it when
requested, rather than injecting its contents into every message. There is no
mandatory expert stage order, automatic PR creation, or merge operation.

The default Platform configuration selects a kagent Harness and native Ollama.
These are installation choices; the role does not require that runtime or provider. It receives
investigation context from the foreman and gathers read-only infrastructure
and observability evidence through Kubernetes, Helm, Prometheus, and Grafana.

Canonical identities live in [the chart’s prompt files](../charts/briquettes/files/agents/). The
[chart](../charts/briquettes/README.md) packages them with agents, tool
bindings, harnesses, model configurations, and the dedicated pool and sandbox
template. Installation values configure native Harness, ModelConfig, RemoteMCPServer,
AgentTemplate and EgressPolicy specs. Shared and per-template tool additions
extend bundled role permissions without copying their tool lists. Agents
explicitly pair reusable Harnesses
and templates; model/provider choice and MCP bindings are independent of role.
Kagent infers integration access, and the chart attaches selected supplemental
policies. Git credentials remain independent of GitHub MCP bindings. Resources use the release namespace, conventionally briquettes.
Kagent pins the prepared identity for a conversation; incompatible tool changes
require fresh conversations.

The [skills directory](../skills/README.md) is published as a separate OCI image.
Release charts use the matching image digest for the selections in each agent's
folder. Spec and implement receive GitHub MCP PR creation/update and read tools;
foreman receives reads and
PR updates for readiness; review receives no GitHub MCP access. Core prompts
require workflow selection from the runtime's skill catalog without naming skill
files. Foreman uses kagent's
skill tools. Platform uses the same skill mechanism for the shared developer
skills, Pocock's `diagnosing-bugs`, and Grafana's `promql`.
The default Spec, Implement, and Review configuration uses the Codex runtime's
skill discovery and loading mechanism.
Skills run in the agent runtime; the Briquettes API pod and shared coding sandbox do
not receive the skill files.
Expert responsibilities and guidance selection are defined in the
[agent prompts](../charts/briquettes/files/agents/).
The roles share technical/reference guidance so coordination, specification,
implementation, and review reason from the same standards. Workflow selections
follow responsibility: access to expertise does not transfer ownership of another
stage. Each role keeps its own conversation; independent review does not inherit
the implementation conversation merely because both can discover the same skills.

Binding a skill makes it discoverable, not fully preloaded. The runtime advertises
catalog metadata; the agent reads relevant instructions and supporting files as
needed. Both the catalog and material actually read cost context, so selection
should respond to observed loading and quality rather than arbitrary knowledge
silos. This follows the [Agent Skills progressive-disclosure design](https://www.anthropic.com/research/equipping-agents-for-the-real-world-with-agent-skills)
and [context-engineering guidance](https://www.anthropic.com/research/effective-context-engineering-for-ai-agents);
neither establishes an optimal skill count for Briquettes.

Preserve upstream methods and supporting files. Limit adaptations to autonomous
discovery and generic cross-role handoffs. Agent prompts own role names, routing,
and execution-tool access, so changing the execution environment does not require
rewriting the skill collection. Implementation hands off independent review;
[Pocock's implementation guide](https://www.aihero.dev/skills-implement) explicitly
accepts separate-session review. The selection folders remain authoritative for
which skills each role receives.

The [per-agent selections](../skills/agents/) contain relative symlinks to canonical
skill folders. Chart packaging derives a compact index of names from these links;
the full skill contents remain exclusively in the OCI image. See the
[skills guide](../skills/README.md) for the preparation workflow.

Before repository work, each agent reads applicable `AGENTS.md` files through
the shared-sandbox tools and follows the repository instructions and referenced
skills. Repository-specific procedures take precedence over general bundled
workflow guidance within the user's assignment. Foreman establishes these
requirements before choosing the next stage; missing prerequisites are reported
rather than skipped.

## Durable coordination

Creation derives the caller's session from the incoming JWT actor name inside
the identity adapter. Briquettes records the foreman's actor/session
binding and freezes the configured repository and all expert bindings. The
item ID derives from the owning session, so equal creation retries resolve the
same item. Conflicting fields fail. A new foreman conversation is needed for a
different work item.

A work-item workflow records expert requests through Temporal Updates. Separate
activities dispatch requests and deliver notices. Briquettes records each expert
conversation before sending its first message, so the expert can resolve
repository tools as soon as it starts. Each expert reuses its conversation.

The MCP read and completion tools resolve the caller's item from its conversation,
without accepting an item ID. Briquettes verifies the recorded foreman actor and
session in the application service, and the workflow independently checks
completion ownership. The list tool and ID-based REST detail reads remain global.

Completion records a summary and caller, marks the item completed, and closes
its workflow after accepted handlers, dispatches, notices and sandbox cleanup finish.
The completion update can return before sandbox deletion. Equal completion
summaries return retained state; conflicting summaries fail. Expert task completion never closes
the item.

## Discovery and recovery boundaries

REST and MCP collection reads return all retained work items. Backend visibility
paging is internal and eventually consistent; exact reads work after creation.
There are no public filters or cursors and no REST creation endpoint.

The machine listener verifies the issuer, signature, Briquettes audience, and
lifetime of Substrate actor JWTs. It resolves the actor against kagent's pinned
context and checks the agent's tool grant. Work-item operations also check the
recorded assignment or owning foreman. kagent response callbacks use separate
controller-issued JWTs bound to the registered callback and provider task.

See the [tool contract](workflow-contract.md), [webhook delivery](events.md),
and [storage and recovery](operations/storage-and-recovery.md).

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
retry. After recording readiness/failure, a notification activity sends
into the existing foreman session using A2A.

The private lifecycle policy in `internal/coordination/sandbox_lifecycle.go`
owns sandbox status/error transitions and their guarded no-ops, using the existing
optional sandbox summary as its only state. Workflow orchestration owns activity
scheduling, retries, cancellation, identity/expiry observations and notices.

The work-item lifecycle owns sandbox cleanup on completion and cancellation.
Closure stops preparation retries and notifications while each active bounded
attempt settles in a disconnected scope, preserving late creation identities.
Only then does a narrow deletion activity invoke the existing provider adapter.
One recorded activity schedule supplies a two-minute total retry budget, with
thirty-second attempts; worker restarts do not reset it. Cleanup runs independently
of item cancellation and keeps the workflow alive until its outcome is retained.
Conversation cancellation keeps its existing bounded session cleanup.

Public `sandbox.status` reports one lifecycle: preparing, prepared, deleting,
deleted, or error. Closure moves it to deleting before draining preparation; late
preparation results cannot restore an earlier status. Errors include a public
explanation. The provider must confirm deletion or absence. Failures retain the
item outcome and fall back to existing expiry; unknown identity never triggers
creation recovery. An item without a sandbox request has no sandbox summary.
The UI shows “Not requested” when that summary is absent. An existing sandbox
summary with a missing, null, or empty status shows “Unknown” with a neutral
question-mark icon in both the work-item and conversation views.
Expert completion while the item remains open does not delete its shared workspace.
Previously closed workflows keep their existing expiration behavior. There is no
separate cleanup service or guest-command registry. Environment deletion can
interrupt accepted commands/file operations while work-item and conversation
history remain available.

Sandbox routing scans retained visibility memos and queries only conversation
candidates, matching the owning foreman
(with its recorded actor identity) or a recorded expert conversation on a
unique retained work item. It fails closed on absent/ambiguous membership or a
completed item. Authoritative state rechecks memo membership, and all visibility
pages are scanned before accepting a unique match. Unrelated workflow histories
are not queried. This prototype inherits eventual
visibility; a newly invisible association can yield temporary unavailability.
File/process operations additionally check live sandbox readiness and expiration.
Briquettes resolves each sandbox from the authenticated caller's recorded work-item
membership and applies the server-side tool grant before sandbox I/O.

The sandbox's own egress and injected Git credentials bound its external authority;
expert integrations stay in their sessions. The chart attaches repository-origin
grants, a configurable development policy for public npm, Go module/checksum and
storage downloads, and GitHub source/API/release downloads, plus any separately
managed policy references. Grants are additive and cover every path on an
allowed HTTP(S) origin, including all Google storage buckets when
`service-18.example.invalid` is allowed. Direct GitHub HTTPS remotes use the GitHub
Secret's Git Authorization key through gateway header replacement; a GitHub-scoped
Git configuration supplies an inert placeholder for clone, fetch, and push. The
Secret holds a Basic Authorization value derived from the same token used for PRs.
Cloning remains per work item rather than part of template preparation. GitHub
grants likewise permit other paths on that origin. They do not impose repository, package, bucket, or
read-only restrictions. Other destinations remain denied by default.

## Shared sandbox tool execution

The sandbox file/command tools operate on the shared repository checkout. Briquettes
resolves each caller's work item, delegates reads/writes to kagent's existing
file-transfer API, and delegates commands to its process API. Exact text edits
and file-page formatting happen in Briquettes. Directory listings use the sandbox's
`ls`; searches use its `grep`; bash uses the installed Bash shell.

Shell execution starts a native process and observes it for at most 30 seconds.
Fast commands return completed output; longer commands return a handle for
subsequent reads and cancellation. Each read resumes from caller-supplied byte
offsets within the existing output budget. Returned handles can be used through
any Briquettes replica; no command registry or receipt files are created. A lost
start response may leave a running command without a recoverable handle. Native
process state can be lost on guest restart or retention expiry. File listing
and search remain synchronous.

Briquettes supplies no shell execution timeout; the guest's existing one-hour
watchdog remains. The Bash wrapper still cleans up ordinary background children
when their shell exits, and explicit cancellation requests process-group
termination. Reads ending or being cancelled leave commands running. Expert
instructions own observation and command cleanup before handoff. Work-item closure
now deletes the whole environment; it adds no separate command drain, handoff lock
or command completion notifications.

Ordinary chat sends insert a local user entry before awaiting session creation or
provider acceptance. An application-level delivery provider retains these entries
across route changes independently of refreshed transcript queries. The submitted
message ID reconciles with canonical user-entry identity; the returned task ID
tracks the encompassing execution. A shared transcript divider shows Sending
before acceptance, then the execution state (Queued, Working, Completed, or the
reported outcome). Accepted sends leave no separate receipt. User messages retain
a plain divider when the agent begins; consecutive agent tools and text share an
agent byline, including turns that begin with tools. Briquettes-authored internal
notices still reach the foreman, but are omitted from client task history and
transcripts. Sandbox and expert progress remain visible through structured
work-item state.
See [operator workspace recovery](operations/storage-and-recovery.md#operator-workspace-recovery)
for rejection, uncertainty, and browser-storage limits.

A new operator request creates a task; subsequent messages can continue that
task. The public API uses standard tasks and explicit continuation IDs. Briquettes validates typed
question answers to the pending native execution. Lightweight conversation-role
memo in Temporal visibility supports discovery, and an optional owning-work-item
hint provides direct membership validation without querying unrelated workflows.
Latest history windows use metadata scans/refresh cursors because the pinned
provider’s pages are ascending; bounded content excerpts and independent active
task discovery keep long conversations usable.
