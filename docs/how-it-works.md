# How Briquettes works

Briquettes creates a repository work item and binds a Foreman conversation from the
repository’s team. The Foreman sends the context each expert needs, retrieves their results,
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

## Request middleware

`internal/server.New` registers routes separately for the browser and machine
listeners. Request logging wraps both listeners. Each exposes a public health
check. API and MCP routes bound request bodies before decoding.

| Route | Middleware and identity |
| --- | --- |
| Workspace documents, REST, A2A and streams | `browserSession` loads the session through SCS, checks origin and user identity, renews the unexpired session, and limits the request lifetime to the resulting expiry. It adds the actor to the request context. |
| Sign-in, OAuth login and callback, agent card | `publicPage` sets cache and referrer headers. OAuth completion verifies the login challenge. |
| Machine MCP | `mcpserver.New` wraps the MCP transport with `auth.ProtectAgent`. It verifies agent credentials and resolves the calling agent and session. |
| Machine response webhook | `authenticateCallback` verifies the signed delivery against the work item and delegation in the route. The handler checks the provider task ID against the body. |

REST and webhook requests pass through OpenAPI validation after authentication.
The generated strict server routes those requests to handlers that translate
application results into OpenAPI response types. Its error handler maps shared
application errors to HTTP responses and keeps internal diagnostics in the logs.
MCP tools return application results directly. A2A uses its own JSON-RPC binding.

Briquettes reads `BRIQUETTES_NAMESPACE` once at startup. The kagent adapters use it
to resolve agent and sandbox template names. The kagent identity lookup
rejects agents outside that namespace before the work-item service runs.
Work items retain the assigned names. Authentication never loads a work item.
The work-item service matches the authenticated agent and conversation against
the saved assignment and checks foreman ownership for owner-only operations.
Kagent tool bindings determine which tools each agent can invoke.

## Workspace and client boundary

Browser users sign in through the organization-owned GitHub App. Briquettes
checks direct membership in the configured team and issues an opaque session
cookie with an absolute expiry of eight hours by default. SCS stores hashed
session tokens and session data in PostgreSQL. A session expires after 30 minutes
without authenticated workspace requests by default. Requests extend that
deadline up to the absolute expiry.
The session status endpoint reports the current deadline without extending it.
Background workspace polling counts as activity. Sign-out revokes the session
record and clears the cookie. Sessions survive Briquettes restarts when the database
is retained. The shared workspace uses GitHub user identity
for user action logs. Users can see their GitHub handle and sign out
from Account at the bottom of the desktop sidebar. On mobile, the handle and
sign-out action are visible at the bottom of the navigation drawer. Browser
authentication also covers REST, A2A, and task streams. Each observation ends at
the deadline established when its request starts. A renewed session can open a
new observation. The task continues independently.

The Ember workspace uses Joinery Auth's cookie adapter and session service for
authenticated requests, account state, sign-out, and synchronization across
browser tabs. Briquettes binds API requests to the user identified by the initial
workspace document and reloads a stale tab when the signed-in user changes.
The workspace checks the server's sliding deadline before redirecting to sign-in.
Go serves the sign-in page and the GitHub OAuth flow.

Briquettes uses SCS to store both browser sessions and ten-minute OAuth login
challenges. JWX verifies agent and webhook tokens against each provider's
published signing keys.
Machine tokens allow up to 30 seconds of clock skew. PostgreSQL enforces the
current browser session expiry.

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
provider credentials or database dependency enter a client.

Configured foreman provenance scopes contexts, including those without work
items. Retained expert membership takes precedence over changed configuration;
users may inspect experts but may send/cancel only foreman tasks. Both
browser authentication and context scope apply. Expert bindings remain frozen
at work creation.

Provider task history remains authoritative for executions. Standard subscriptions
carry native status/artifact payloads with thought parts excluded. Ember presents
them as transcript entries, while optional bounded workspace views provide history,
truncation notices and normalized tool labels. A disconnected subscription stops
observation, not execution. `returnImmediately` controls whether a send waits for
completion/input; expert coordination remains durably queued and asynchronous.
Briquettes delegation IDs map privately to provider execution references.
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
eligibility across navigation. Users can check uncertain sends without
repeating them. REST operations and wire types in `web/app/api/generated` come
from `api/openapi.yaml`. Briquettes generates the Go contract separately. The app
retains its native POST SSE transport and task projection. Joinery’s Message
Scroller owns edge observation, following streamed content, jump commands and
preserving the reading position when history is prepended. Briquettes owns grouping,
tool activity, unread identity and focus on the turn selected by the Ember route.
Older transcript rows defer offscreen layout. The newest turns and the task
opened by a link use their actual heights to stabilize the opening scroll
position. The sidebar lists recent work items and highlights the current item while
viewing its Foreman or expert conversations. Question forms use Joinery RadioGroup/Checkbox primitives and
Formwright's POJO validation/submission lifecycle. Briquettes retains all-visible
questions, single-choice/free-text mutual exclusion, correlated answer wire
identity and uncertainty warnings; failed submits do not reset the draft.

The team panel, work cards, and swim lanes use the foreman and expert entries
from the work item. Experts appear as pending when a request is recorded and
link to their conversations once the work item contains the session ID. Swim
lanes visualize parallel requests across those conversations. Work
cancellation records intent and queues cleanup atomically. The API can
acknowledge cancellation before the provider finishes stopping work.

## Ownership and tools

One process hosts HTTP, MCP and River workers. Helm runs the catalogue
controller in a separate Deployment. It watches kagent Agents, Harnesses,
AgentTemplates, ModelConfigs, EgressPolicies and labelled prompt ConfigMaps
through a namespace-scoped controller-runtime cache. Only the elected leader
projects changes into the shared PostgreSQL database.

The leader also calls kagent's `ListToolServers` every minute. It keeps the
servers and advertised tools visible in the configured namespace. A failed
request leaves the previous inventory intact. Named templates retain their
own tool selections and approval settings even when discovery omits a tool.
Neither source establishes what a running session can use. Subagent aliases
refer to other named templates in the same namespace.

| Package | Responsibility |
| --- | --- |
| `auth` | Authenticates callers. Its GitHub and kagent adapters handle provider credentials. |
| `config` | Loads repository and team settings and lists the repository choices for HTTP and MCP. |
| `actors` | Records identities for attribution independently of login credentials. |
| `agents` | Maintains the [Agent catalogue](operations/storage-and-recovery.md#agent-catalogue) independently of Work item creation. |
| `workitems` | Owns creation, the retained roster, conversation bindings, expert discovery and closure. |
| `delegations` | Accepts expert messages, delivers them in order and processes saved response events and schedules foreman notifications. |
| `sandboxes` | Prepares and deletes sandboxes, records clone progress and controls access to the shared checkout. |
| `conversations` | Checks membership, reads conversation history, delivers foreman notices and cancels active conversations. |
| `jobs` | Defines durable operations, scheduling and provider lock contracts. |
| `jobs/postgres` | Registers River workers, inserts jobs in the current transaction and serializes provider calls across replicas. |
| `pkg/pgxtx` | Carries a pgx transaction across calls sharing one connection pool. |
| `postgres` | Opens the connection pool, manages transactions and runs ordered migrations. |

`cmd/api` selects the concrete dependencies, passes them to the feature
constructors and registers job handlers. HTTP and MCP handlers define the
service interfaces they consume. Application services define their repository
interfaces so tests can substitute in-memory implementations. The delegation
service handles dispatch. The sandbox worker prepares and deletes checkouts.
Conversation delivery routes notices and cancellation requests to the saved
sessions.

HTTP and MCP receive separate command and query interfaces. Work item commands
load only the state needed to enforce assignment and closure rules. Queries
build workspace details across aggregates or read individual bindings directly.
HTTP creation and MCP completion query the detail after commit. If the read
fails, the change remains committed. Reuse the creation request ID on retry.

Application services decide which operations commit together. The initiating
service calls `Begin` for creation or `BeginWorkItem` to lock an existing item
and check whether it accepts work. It immediately defers `Rollback`, passes the
returned context through participating services and calls `Commit` on success.
Rollback after commit is harmless. Participating services use that context
sequentially without starting nested transactions.

PostgreSQL adapters resolve the connection through `pkg/pgxtx`. Reads join a
transaction when present. Atomic writes and queue inserts reject a missing
transaction or one from a different pool. Provider calls run outside the
transaction. Background jobs start with a fresh context.

Creating an item saves its actor, team members
and optional sandbox template together. Message submission, sandbox requests
and closure lock the item before changing it. If queue insertion fails, the
change rolls back and the caller can retry.

### kagent adapters

`cmd/api` opens the control API and A2A gateway connections once through
`internal/kagent`. Each feature defines the interfaces it consumes. Its
`kagent` subpackage translates between those contracts and the provider.

| Package | Responsibilities |
| --- | --- |
| `agents/kagent` | Reads namespace-scoped Harnesses and paginated Agents from the shared control connection. |
| `workitems/kagent` | Creates sessions for both the foreman and experts. Work item creation and delegation dispatch share this adapter. |
| `delegations/kagent` | Sends messages, reads task outcomes and handles response webhook URLs and payloads. |
| `conversations/kagent` | Reads history, delivers notices, cancels active requests and authorizes browser A2A operations through the conversation service. |
| `sandboxes/kagent` | Manages runtime preparation and deletion. A separate tools adapter runs file and process operations on the assigned checkout. |

Each adapter borrows only the SDK clients it needs. The operation that opens
an agent or session connection releases it. Shutdown drains workers before
closing the shared connections and the database pool. Conversation history
stays in kagent.

Creation saves the full team with the work item. The user-facing conversation
stays separate from delegated tasks in the API. `br_list_experts` takes no
arguments and returns the other members of the assigned team. The foreman
cannot delegate to itself.

Workers call providers outside database transactions.

In the default chart, the foreman has discovery, read, messaging, response retrieval,
sandbox request, and completion tools. Experts receive the foreman's message.
The foreman and Platform can check sandbox status and read, list, or search
files. Spec, Implement, and Review can also change files and run commands.
Briquettes resolves the sandbox from the recorded conversation. Concurrent access
is permitted without writer locks.
Repository context remains attached to the item; preparation clones it when
requested, rather than injecting its contents into every message. There is no
mandatory expert stage order, automatic PR creation, or merge operation.

The default Platform configuration selects a kagent Harness and native Ollama.
The installation can select a different runtime or provider. Platform receives
investigation context from the foreman and gathers read-only infrastructure
and observability evidence through Kubernetes, Helm, Prometheus, and Grafana.

Canonical identities live in [the chart’s prompt files](../charts/briquettes/files/agents/). The
[chart](../charts/briquettes/README.md) packages them with agents, tool
bindings, harnesses, model configurations, and the dedicated pool and sandbox
template. Installation values configure native Harness, ModelConfig, RemoteMCPServer,
AgentTemplate and EgressPolicy specs. Shared and per-template tool additions
extend the bundled permissions without copying tool lists. Each agent pairs a
reusable Harness with a template. Installations choose models, providers and
MCP bindings independently.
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
The bundled agents share technical guidance so coordination, specification,
implementation, and review reason from the same standards. Workflow selections
follow responsibility: access to expertise does not transfer ownership of another
stage. Each expert keeps its own conversation; independent review does not inherit
the implementation conversation merely because both can discover the same skills.

Binding a skill makes it discoverable, not fully preloaded. The runtime advertises
catalog metadata; the agent reads relevant instructions and supporting files as
needed. Both the catalog and material actually read cost context, so selection
should respond to observed loading and quality rather than arbitrary knowledge
silos. This follows the [Agent Skills progressive-disclosure design](https://www.anthropic.com/research/equipping-agents-for-the-real-world-with-agent-skills)
and [context-engineering guidance](https://www.anthropic.com/research/effective-context-engineering-for-ai-agents);
neither establishes an optimal skill count for Briquettes.

Preserve upstream methods and supporting files. Limit adaptations to autonomous
discovery and handoffs between agents. Agent prompts describe responsibilities, routing,
and execution-tool access, so changing the execution environment does not require
rewriting the skill collection. Implementation hands off independent review;
[Pocock's implementation guide](https://www.aihero.dev/skills-implement) explicitly
accepts separate-session review. The selection folders remain authoritative for
which skills each agent receives.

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

Work-item creation records the repository and team before
allocating its active Foreman conversation. The item ID is independent of the
conversation ID and lets an equal retry recover the same item and assignment.
Briquettes records the conversation relationship before the client can submit the
first message.

Briquettes records each expert request and enqueues dispatch in one transaction.
The worker records the expert conversation before sending the first message.
Subsequent messages reuse that conversation. The worker preserves submission
order within a work item and records send intent before contacting kagent.
Only a confirmed busy rejection allows an automatic resend.

MCP resolves the caller's conversation to one work item. The service reads
the item and frozen team together, verifies the pinned agent and checks foreman
ownership for commands. Completion records the summary and caller and queues
sandbox deletion. Repeating the same summary succeeds. A different summary
conflicts. An expert's response never closes the work item.

## Discovery and recovery boundaries

REST and MCP list assigned work items, newest first. The unique conversation
index makes a newly assigned item immediately discoverable from any replica.
The create request ID is scoped to the creator's issuer and actor ID. A retry
reuses the stored assignment and stable session creation request.

`internal/auth/github` authenticates browser users. `internal/auth/kagent`
verifies signed callbacks and resolves the pinned agent for a Substrate actor.
Both machine credentials use `internal/auth/signedtoken` for JWT verification. Browser and agent
authentication both put an `auth.Actor` in the request context. Only an
agent carries a session binding. Creation, completion and cancellation record the
actor and time of the transition. Background updates leave these fields intact.
MCP uses its conversation ID to locate the work item. Coordination checks the
identity against the frozen assignment. kagent controls tool availability.
kagent response callbacks use separate
controller-issued JWTs bound to the registered callback and provider task.

See the [tool contract](workflow-contract.md), [webhook delivery](events.md),
and [storage and recovery](operations/storage-and-recovery.md).

## Shared sandbox

Repository configuration optionally selects a sandbox template. Its binding is
frozen privately when the work item is created. Creating an item never creates
a sandbox. The foreman's argument-free `br_request_sandbox` tool records
preparation and queues a job. The worker persists the sandbox ID and expiration,
marks the clone start before calling the provider, and saves the process ID for
reconnection. An uncertain start is never repeated automatically. The outcome
and its foreman notification job commit together.

Completion and cancellation stop admission and schedule deletion. Preparation
and deletion use the same PostgreSQL advisory lock so a late creation can
record its identity before cleanup. Deletion has a persisted two-minute budget
with thirty-second attempts. A failure leaves the recorded item outcome intact.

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
There is no
separate cleanup service or guest-command registry. Environment deletion can
interrupt accepted commands/file operations while work-item and conversation
history remain available.

Briquettes records each conversation on the work item before dispatch to an assigned
participant. Sandbox routing resolves the unique conversation binding and checks
the open work item and its frozen team.
File/process operations additionally check live sandbox readiness and expiration.
Briquettes resolves each sandbox from the authenticated caller's recorded work-item
membership before sandbox I/O. kagent tool bindings determine tool availability.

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
See [workspace recovery](operations/storage-and-recovery.md#workspace-recovery)
for rejection, uncertainty, and browser-storage limits.

A new user request creates a task; subsequent messages can continue that
task. The public API uses standard tasks and explicit continuation IDs. Briquettes validates typed
question answers to the pending native execution. PostgreSQL indexes the conversation bindings. Work-item-scoped REST reads
validate membership against the named work item.
Latest history windows use metadata scans/refresh cursors because the pinned
provider’s pages are ascending; bounded content excerpts and independent active
task discovery keep long conversations usable.

## Agent directory and profiles

Workspace Users browse the configured namespace's Agent catalogue from Agents
on desktop or mobile. The directory defaults to active identities, with search
and an option to include archived Agents. Cards and direct profile links use
resource UIDs; a same-name replacement has its own profile and derived appearance.

Profiles use the existing PostgreSQL projection without provider reads or refresh
operations. Summary reads omit prompt bodies and related collections. Detail
reads assemble one consistent SQL snapshot using retained foreign keys, including
incomplete references and archived Agents. Related configuration is current
catalogue information, not a historical execution snapshot.

The profile exposes reported preparation, independent Agent health notices and
whether a previous revision was prepared. Briquettes retains provider status details
and deployment identifiers internally. Harness, provider, model and section
shortcuts remain visible in a desktop sidebar and precede the document on narrow
screens. Instructions use the Workspace's sanitized Markdown renderer; supporting
libraries, configured tool access and additional network grants use Joinery
disclosures. Configured skill names do not establish installation, discovered
tools do not determine effective access, and model configuration does not prove
connectivity. Team integration, editing, historical prompts and operational
refresh remain deferred.
