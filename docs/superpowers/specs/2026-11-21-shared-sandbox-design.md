# Shared sandbox: first increment

Status: approved in conversation; implemented and locally verified. This document
records the agreed direction and implementation choices below; it does not
authorize deployment.

## Outcome and scope

The foreman can coordinate experts that inspect the demo repository, author a
Markdown document (including a specification when useful), review it, and push a
branch. No pull request is created. The foreman chooses useful experts and their
order; there is no mandatory spec/implement/review pipeline.

Call the environment a **sandbox** consistently. A work item is created first.
Its repository configuration selects the sandbox template, but creation remains
on demand through the foreman's argument-free `br_request_sandbox()` tool. Briquettes
creates the sandbox and clones the configured repository inside it. The request
returns promptly; Briquettes later sends a readiness or failure message into the
existing foreman conversation.

One sandbox belongs to a work item in this increment. All its recorded expert
sessions may use it concurrently. Experts do not supply work-item IDs, sandbox
IDs, repository URLs, or template selections in sandbox tool calls. There are no
exclusive assignments, writer locks, role-specific sandbox permissions, or
separate environment selectors. Membership routing prevents accidental access
to another item; it is not a new JWT security-hardening milestone.

## Approaches

The selected approach is Briquettes-owned sandbox access through Briquettes MCP tools.
Experts retain their session identities; Briquettes resolves their work item and
uses its own existing kagent caller identity for sandbox operations. Native
direct sandbox MCP access would instead require a common owner credential or
supported caller credential propagation; native sandbox collaborator grants do
not exist at the pinned version. See the [source research](../../research/2026-11-21-kagent-sandboxes.md).

The sandbox permits shared access; the foreman directs the work and coordinates
the experts. Briquettes supplies capabilities and reports outcomes without imposing
an additional collaboration protocol through expert prompts.
Mandatory single-writer leases or separate sandboxes per role would introduce
restrictions the user does not want for this experiment. Creating a sandbox
automatically with every work item would allocate resources for discussion-only
work, so it is explicitly rejected.

## Configuration and initial image

Add an optional repository `sandbox` binding containing `namespace` and
`template`. Both must be present together and use the existing resource-name
validation conventions. Repositories without a binding remain usable for
conversation-only work; requesting their sandbox fails before external I/O.
Freeze the binding privately with the repository URL/base branch when the item
is created. Do not expose Kubernetes template references as agent tool inputs.

Start with kagent's published `sandbox-guest` image as both the installation's
guest image and the template's tools image, pinned to a verified release digest.
It contains Bash, Git, and CA certificates. Validate this use and writable
directories before any live demo; a custom image is unnecessary unless that
check fails. No Go compiler, GitHub CLI, or model runtime is needed for the
Markdown exercise. Configure Git author name/email as non-secret template
environment values; do not assume an expert can commit without them.

Homelab selects the demo repository through the existing Git proxy route. Its
Git remote stays on that proxy for clone, fetch, pull, and push. Credentials
remain in agentgateway; the sandbox receives none. Sandbox egress initially
allows the existing shared gateway origin. This allows other paths on that
origin too: the user explicitly accepts that limitation for this increment.
Dedicated Git hostname/path isolation and repository-specific gateway policy
are deferred. The Git route does not support GitHub REST API or PR creation.
Keep concrete endpoint and image values in their owning manifests.

## Tool contract

The foreman receives `br_request_sandbox()` in addition to its existing tools.
It returns `status: preparing|ready|failed`, plus a bounded `error` for a failed
request. Calling it repeatedly observes the same preparation; it never creates
another sandbox or automatically reruns a failed/uncertain clone.

All five experts receive these tools, scoped automatically to their item's
sandbox. The `br_` prefix distinguishes Briquettes's tools from both kagent's
built-in session tools and native sandbox MCP tools:

| Tool | Arguments and behavior |
| --- | --- |
| `br_get_sandbox` | No arguments; preparation status, expiration and bounded failure; observe live expiration when ready |
| `br_read_sandbox_file` | `path`, optional `offset`/`limit`; numbered text pages |
| `br_write_sandbox_file` | `path`, `data_base64`, optional decimal `mode`; replace file |
| `br_start_sandbox_process` | `command` argv array, optional `cwd` and `env`; returns `process_id` immediately |
| `br_get_sandbox_process` | `process_id`; state and exit code when exited |
| `br_read_sandbox_outputs` | `process_id`, optional stdout/stderr offsets; available base64 output and continuation offsets |
| `br_kill_sandbox_process` | `process_id`; kill within the item's shared sandbox |

No process ownership/permission registry is added. A process handle is scoped by
the resolved sandbox; knowing a handle for another sandbox grants no access.
Relative paths and omitted `cwd` resolve to the checkout at
`/data/workspace/repository`.
Absolute paths remain sandbox paths, not host paths. A path prefix is not an OS
security boundary when arbitrary execution is allowed.

Use the upstream MCP limits: 1 MiB decoded writes and combined output per call;
text pages at most 2,000 lines or 32 KiB, with lines cut at 2,000 bytes. Image and
binary-file presentation are deferred; these tools must report unsupported
content explicitly. No global template or sandbox discovery, suspend/resume,
delete, or replacement tools are exposed in this increment. Existing expert
message/read tools and polling behavior remain unchanged.

## Durable preparation and continuation

The existing work-item workflow owns preparation. No second application database,
generic event bus, or separate sandbox orchestrator is introduced. A workflow
Update records `preparing` and returns; a workflow coroutine runs activities
afterward. Do not keep the existing expert-message mutex across preparation or
notification I/O. Repeated requests join the same state even if the MCP wait is
disconnected.

The public item has an optional `sandbox` summary: `status`, `expires_at` when
known, and bounded `error` when failed. Provider sandbox IDs, request IDs, clone
process IDs and notification references remain private workflow state. Add the
public summary to OpenAPI before implementing it, and regenerate wire types.

Preparation steps are:

1. Create through the official kagent sandbox client using a persisted stable
   request ID derived from the item. Retry only classified transient lifecycle
   errors with the identical request. Respect both runtime state and operation;
   a pending operation must not be mistaken for readiness.
2. Start `git clone --branch <base> -- <url> <checkout>` once, using argv rather
   than interpolating shell data. Disable interactive Git prompting. Retain its
   process reference before observing it.
3. Observe output through the process stream, require a successful process exit,
   and record `ready` before attempting foreman notification. Output is bounded.

Creation retries are safe; process starts are not. The clone-start activity has
one attempt. An uncertain start or lost start-activity result records a failed
preparation with an explicit uncertainty explanation, without starting another
clone. With a durably recorded process ID, read-only observation may reconnect;
a missing clone process or expired sandbox fails preparation. After readiness,
process-handle eviction alone does not invalidate repository files or block new
commands; a selected missing handle returns an error. No permanent clone-process
health probe is introduced. Do not build automatic
replacement, clone deduplication scripts, or repair commands in this slice.
Temporal preserves recorded progress; it does not promise exactly-once commands.

Briquettes sends one outcome message into the owning foreman session through the
official A2A `ForSession` path, with immediate acceptance rather than waiting for
the foreman's answer. Never create a new foreman session. Notification text
lives in embedded files and states readiness/failure plus the work-item context;
it does not include raw provider IDs, tool transcripts, or instructions copied
from repository content.

Record notification intent and accepted task reference in workflow history.
Retry a send only when kagent's structured error proves it was not accepted
(including the supported busy case); use Temporal timers, not a local queue.
An ambiguous send or lost activity completion must not cause an automatic
duplicate turn. Retain delivery failure/uncertainty separately from sandbox
readiness, log it, and let `br_get_work_item()` remain the recovery read. No general
notification reconciliation service is added. Message IDs alone do not provide
continuation-send deduplication.

Implementation choices: bound preparation to ten minutes, each lifecycle attempt
to two minutes, clone start to thirty seconds, and notification delivery to two
minutes. Use named constants and capped retry intervals. Stop initiating new
preparation steps or notices after work-item completion; drain active bounded
activities before the item workflow closes. Completion does not delete the
sandbox. Native expiration remains responsible for cleanup, with the existing
one-hour default; activity does not renew it. Expired/failed sandboxes are not
automatically replaced in this increment.

## Expert-session routing

Sandbox tool calls must resolve a session recorded under the work item. The
first expert may call a tool before its message-send activity returns, so record
the expert's session **before dispatching its first message**: explicitly create
the session with the official idempotent API, retain it, then send into it. Keep
one session per expert and retain existing overlapping-send protection.

For this prototype, reuse retained-item discovery to find the unique recorded
expert session instead of adding an index database or binding workflow. Match
the exact session, require the item to be open, and reject absent or ambiguous
membership before sandbox I/O. Discovery is eventually consistent and scans
retained items; a not-yet-visible item can produce a transient unavailable result.
Never fall back to a global/default sandbox. This is a deliberate small-scale
limitation, not a scalability promise. A dedicated lookup can follow if needed.

## Acceptance and boundaries

Default checks use the Temporal in-memory environment and local protocol servers,
with no Docker, cluster, secrets, GitHub writes, or model calls. Establish prompt
return, idempotent preparation, separate expert sessions sharing one sandbox,
first-message tool routing, bounded I/O, frozen configuration, completion races,
and no duplicate process starts or notifications after uncertain responses.

A separately authorized live acceptance run asks the foreman to coordinate a
small Markdown contribution in the demo repository. Appropriate experts may
create a specification, implementation notes or documentation; no fixed pipeline
or canned file is required. Success is a pushed non-base branch and a concrete
summary of the document and review. No PR or merge is performed.

JWT verification hardening, expert-result webhooks, task-stream UI work, writer
locks, per-role permissions, dedicated Git hostname, sandbox renewal/replacement,
and a custom development image are deferred. Do not claim these protections or
recovery guarantees. Homelab edits/rendering are local only; its AGENTS.md
requires permission before any cluster access, including read-only inspection.
