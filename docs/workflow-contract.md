# Work-item and tool contracts

The REST contract lives in [OpenAPI](../api/openapi.yaml). Go wire
types, interfaces, routing, and clients are generated into `pkg/briquettesapi`;
domain models remain independent of generated transports.

## Briquettes tools

| Tool | Input | Output | Exposure |
| --- | --- | --- | --- |
| `br_list_repositories` | Empty object | `repositories` array of `name`/`url` only, sorted by name (empty: `[]`) | Foreman |
| `br_find_work_items` | None | All retained `items` | Foreman |
| `br_get_work_item` | None | Current conversation's current/retained item | Foreman |
| `br_list_experts` | Empty object | `experts` array of `expert_id` and `description` | Foreman |
| `br_send_expert_message` | `expert_id`, `message`, optional `delegation_id` | `delegation_id` | Foreman |
| `br_get_expert_response` | `delegation_id` | `status`, available `response` and `error` | Foreman |
| `br_complete_work_item` | `summary` | Full completed item | Foreman |
| `br_request_sandbox` | None | `status`, optional `error` | Foreman |
| `br_get_sandbox` | None | `status`, optional `expires_at`, `error` | Foreman and all experts |
| `br_sandbox_read_file` | `file_path`, optional `offset`, `limit` | Readable numbered source | Foreman and all experts |
| `br_sandbox_write_file` | `file_path`, `content` | Readable completion/error | Spec, Implement, Review |
| `br_sandbox_edit_file` | `file_path`, `old_string`, `new_string`, optional `replace_all` | Readable completion/error | Spec, Implement, Review |
| `br_sandbox_list_files` | Optional `path` | Directory entries and sizes | Foreman and all experts |
| `br_sandbox_grep_file` | `pattern`, `path`, optional `recursive`, `ignore_case` | Matching paths, line numbers and text | Foreman and all experts |
| `br_sandbox_bash` | `command` string, optional `description`, `wait_seconds` | Completed output/error or running command handle | Spec, Implement, Review |
| `br_sandbox_read_command` | `handle`, optional output offsets and `wait_seconds` | Status, incremental output, offsets, exit code | Spec, Implement, Review |
| `br_sandbox_cancel_command` | `handle` | Observed status after process-group termination | Spec, Implement, Review |

No expert has work-item or peer-messaging tools. Experts receive the context the
foreman chooses to send, without automatic ticket, repository, or result-schema
injection.

Tools use stateless Streamable HTTP at `/mcp`. Authored input schemas live in
[`internal/mcpserver/schemas`](../internal/mcpserver/schemas/) as separate JSON
files. The sandbox file/command tools return MCP text content without a
structured JSON output schema; other tool output schemas are SDK-generated. Expert
answers have no business-result JSON Schema: only explicit work-item commands
validate changes to application state.

Spec, Implement, and Review can inspect or change the repository after sandbox
preparation. Platform can use its infrastructure tools as soon as the work item
is open and read repository files once the foreman prepares the sandbox.

## Creation and ownership

An authenticated user creates a repository work item through
`POST /api/work-items` with `request_id`, `repository`, `title`, and
`description`. The repository is a configured name with an explicit team
reference. Briquettes freezes its remote, base branch, sandbox template, and
resolved team. Each assignment retains the Agent UUID and deployed name.
New reservations require an active catalogue entry for the Foreman and
each expert. A `503` response lists missing names. In that case Briquettes
saves no reservation or sandbox request.
Health conditions do not affect assignment. A retry recovers the original
team even if the catalogue or repository configuration has changed.

Success returns `201 Created`, the work item with its Foreman context ID, and
a `Location` for the item. Briquettes exposes the item once its Foreman is assigned.
The client sends the first message through A2A.
Briquettes scopes the request ID to the authenticated caller's issuer and stable
actor ID. The server supplies this identity. Use the same ID after an uncertain
result to recover the same item and conversation. Reuse with different fields
returns `409 Conflict`.

The REST creation operation assigns the Foreman conversation. Agent tools act on
the work item linked to the caller’s conversation.

The repository stays on the item. Sending an expert message does not
automatically include it. The foreman supplies any relevant repository context
in message text.

## Messaging and responses

`br_list_experts` lists the caller's assigned experts with their frozen
delegation guidance. Pass the exact `expert_id` from that list to
`br_send_expert_message`. The ID is the deployed Agent name. Briquettes resolves
assignments against the team retained on the item.

kagent bindings give agents their tools. Briquettes verifies the authenticated
agent and its linked conversation for work-item operations. Delegation and
completion require the active Foreman. A sandbox tool requires an item
participant.

Sending returns Briquettes's `delegation_id` when the request and dispatch job commit.
Dispatch runs in the background and records the accepted provider references
privately. Each expert keeps a continuing session on the work item.

Before binding a new Foreman or expert conversation, Briquettes checks the Agent
UUID returned by kagent against the frozen assignment and records the session's
prepared revision. A same-name replacement cannot take over the assignment.
On an identity mismatch, Foreman creation fails or the expert delegation
is marked failed without sending the message. Existing bindings are reused.

Omit `delegation_id` to start a new delegation in the expert's session. To continue an
eligible delegation, supply its `delegation_id` and original `expert_id`. Briquettes checks the
provider state before dispatch, continues the original A2A task in the same
session, and returns the original delegation ID. Terminal tasks cannot be
continued.

Briquettes processes saved expert response events asynchronously. A foreman
notification identifies the delegation whose response is available.
Use `br_get_expert_response` with the delegation ID from the send result or the
[notice](events.md). The ID must belong to the caller's work item. The read tool
returns one of these statuses:

| Status | Meaning |
| --- | --- |
| `pending` | Queued, awaiting execution, or still working |
| `completed` | Final answer available in `response` |
| `failed` | The request could not be sent or expert execution failed |
| `dispatch_unconfirmed` | Dispatch could not be confirmed and the expert may have started |
| `canceled` | The request was canceled |
| `rejected` | Expert rejected the request |
| `needs_input` | Native task requires further input |
| `needs_authentication` | Native task requires authentication |

`response` is free-form text when available. The adapter extracts the selected
task's answer and excludes tool and thought parts. For `needs_input`, the
question comes from the current A2A status message. Transport failures and
missing or mismatched references are errors. A response does not automatically
change or complete a ticket.

## Stored record, completion and cancellation

The publication skill includes a visible `Briquettes-Work-Item: <work-item-id>`
line in PR bodies, using the exact Briquettes work-item ID. This links a PR back to
the retained work item and its expert references. Branch-only handoffs include
the same ID. This is an agent publication convention; Briquettes does not validate PR
bodies or require PR metadata for work-item completion.

Each item exposes ticket fields, repository, team key, one `foreman`
conversation and `experts`. The foreman has an `expert_id` and `session_id`.
The `experts` map uses the same IDs as `br_list_experts`. Conversation
responses include `expert_id` and `is_foreman`. Only the assigned foreman
conversation accepts user messages, regardless of the agent name.

Each delegated expert entry contains `session_id` and
ordered `delegations` with Briquettes-owned `delegation_id` values. Before the expert
session is created, `session_id` is empty. Provider
references and dispatch outcomes are private Briquettes state. Kagent keeps its
answers and conversation histories.

Work-item tools resolve the item from the authenticated conversation. The
agent supplies no work-item ID. Briquettes checks the session against the retained
team and verifies Foreman ownership for completion.
Listing still returns all retained items, and REST detail reads remain ID-based.

Spec and implement own creating/updating a shared draft PR and its metadata when
PR delivery applies, reporting its reference and workspace verification to foreman.
Foreman owns readiness and keeps PR-delivery items open until merge is confirmed.
Non-PR workflows follow their repository/user delivery and completion criteria.
PR handoff alone does not complete the item; failed CI checks
and revisions continue through the open item. Work without a repository change
can complete when its requested outcome is delivered.

The completion tool requires a nonblank bounded summary for that conversation's
item. The service does not independently enforce a merge prerequisite; the agent
workflow owns that check. Completion sets the work item’s `summary` and returns the full item while sandbox cleanup may be
pending. Equal summaries return recorded state. Conflicting summaries fail.
The foreman conversation can continue.

Canceling the work item records its status as `canceled` and enqueues cleanup.
It stops queued messages, pending notice delivery and sandbox
preparation. In-flight expert and notice sends are allowed to settle before
cleanup cancels active requests in every recorded conversation, including the
foreman conversation. Requests awaiting input or authentication are included.
Completed requests and conversation history remain. The kagent adapter maps these
requests to A2A tasks and uses the provider listing and cancellation operations.
Canceled items reject new expert messages, completion and sandbox access.
Users can still read retained conversations and message the foreman after either
outcome. These messages leave the work item closed. Both completion and cancellation also clean up the owned sandbox
as described below; completion does not cancel conversation requests.

Conversation cleanup runs concurrently, with up to three attempts per session within
one minute; each attempt is limited to 30 seconds. The provider adapter cancels each bounded
page concurrently so a slow task does not block its peers. Cleanup waits for bounded sends to settle.
Failures are logged and leave the canceled status intact. An unavailable
provider may still be executing tasks. Tasks started externally after cleanup
are outside the cancellation sweep. The browser API exposes graceful work-item cancellation with
`POST /api/work-items/{id}/cancel`; no MCP cancellation tool is exposed.

## Identity and reads

Briquettes records the creator, completer and canceling actor in PostgreSQL.
The REST and MCP work-item responses omit actor identities. The agent
JWT adapter derives the session from the provider's `session-<UUID>` actor name.
Provider scope remains inside that adapter. Briquettes verifies the actor JWT with
the configured Substrate issuer, signing keys, audience, and token lifetime.
Briquettes checks the actor's pinned kagent identity against the team and its
recorded conversation relationship. Raw tokens and full
claim payloads stay inside request verification.

`GET /api/work-items` returns all retained items as `{"items":[...]}`. `GET
/api/work-items/{id}` returns current or retained completed state. Both reads include committed assignments immediately. REST
reads return 200, invalid detail IDs 400, missing items 404, and
unavailable coordination 503. Creation uses the browser listener. Callbacks use the machine listener.

Message/answer and REST HTTP body limits are 1 MiB. MCP request envelopes are
bounded to 2 MiB. Tool arguments are also bounded to 2 MiB. Titles and completion summaries
are bounded to 16 KiB. Descriptions allow up to 1 MiB and delegation IDs up to 128 ASCII characters.
Application identifiers use the bounded identifier syntax. JWT extraction is
bounded to 16 KiB. No invocation budget or generic future lifecycle is imposed.

## Sandbox preparation and tools

Repository configuration may name a template with `sandbox: markdown`. Briquettes
resolves the name in the deployment namespace. The
binding and configured repository are frozen for the item. `br_request_sandbox()`
requires its recorded foreman and an open item, and fails before I/O if no
template is configured. It accepts no selection arguments and returns promptly.
Its statuses are `preparing`, `prepared`, and `error`. Repeated requests observe
the same preparation, including failures, rather than replacing the sandbox.

The optional public `sandbox` summary has `status`, optional `expires_at`, and
optional bounded `error`. Raw sandbox/request/clone identifiers remain private.
`br_get_sandbox` reports status for an associated foreman or expert conversation.
It reports `error` with an explanation when live state is
expired or unavailable. File and process operations require a prepared unexpired
sandbox and an open item. Spec, Implement, and Review share its files and processes.
No process ownership registry or writer lock restricts their coordination.

Completing or canceling a work item stops new preparation steps and notifications,
lets active bounded preparation attempts settle, and deletes any recorded sandbox,
including one left by failed preparation. A creation result arriving during this
drain is retained before deciding whether deletion can run. Expert completion
alone leaves the shared sandbox available while the work item remains open.

REST and MCP work-item details expose one optional `sandbox` lifecycle summary.
Its `status` is `preparing`, `prepared`, `deleting`, `deleted`, or `error`.
`error` contains an optional public explanation bounded to 4,096 UTF-8 bytes;
`expires_at` remains available when known. Provider identities stay private.
The normal progression is preparing → prepared → deleting → deleted. Preparation,
expiration, or deletion failures use error with an explanation. Closing an item
can move a preparation error into deleting to clean up the failed sandbox.
Closure marks deleting immediately, including while active preparation settles;
late preparation results cannot move the lifecycle backward. Only confirmed
provider deletion or absence records deleted. The UI displays this same status.
A completion response may report deleting; retained reads report the final outcome.
Deletion failure preserves completed/canceled status and the completion summary.
An item that never requested a sandbox has no sandbox summary or provider call.

Deletion retries transient failures and lifecycle conflicts for at most two
minutes from its first scheduled attempt, including retry waits. This deadline
survives worker restarts. Permanent failure or exhaustion records error with an explanation
and leaves the existing expiration as fallback. Missing identity also records
error: Briquettes never repeats creation solely to recover an ID for cleanup.
An expired sandbox still requires confirmed deletion or absence to report deleted;
acceptance or a pending provider operation is insufficient.

Provider deletion removes the environment, including repository files and running
processes. It can interrupt file operations or commands accepted before closure;
new access is rejected as soon as the item closes. Work-item and conversation
history remain. Existing creation lifetime and recorded expiration are unchanged.

The `br_sandbox_*` tools provide the local-style file/shell interface through
kagent's existing sandbox primitives. Relative
paths and the bash working directory resolve to `/data/workspace/repository`;
absolute paths remain sandbox paths. Native file transfers enforce the configured
guest root (currently `/data/workspace`); a path outside it is rejected. Each
bash call starts a fresh shell. The
agent's built-in local tools access a different filesystem.

File reads use `file_path`, optional one-based `offset` and `limit`, defaulting to
2,000 lines. Output uses `LINE_NUMBER|CONTENT` without a response byte cap, with long lines
cut at 2,000 Unicode code points. Directory listings use the installed `ls -lAp`
and show file metadata and directory suffixes. Search delegates to installed
`grep -E`, using its extended regular-expression, recursive and case-insensitive
semantics, and returns `path:line:content`. A grep exit status of 1 means no
matches; other unsuccessful exits include their diagnostics. Neither tool
requires a custom runtime or search engine inside the sandbox.

Writes accept text and create parent directories. Edits use exact strings,
rejecting absent or ambiguous matches unless `replace_all=true`; an empty
`old_string` or equal old/new strings is an error. Existing files and resulting edits are bounded to 64 MiB. Reads and writes
inherit the guest file API's supported paths and errors. Shared files have no writer
lock, so the foreman must coordinate overlapping edits. Interrupted writes may
be partial.

`br_sandbox_bash` starts a shell command and waits up to `wait_seconds`
(default 30, range 0–30). Fast commands return combined readable output or a
nonzero-exit error. Commands still running, or with output exceeding one response,
return JSON text with `handle`, `status`, `output`, `stdout_offset`,
`stderr_offset`, `more_output`, and `exit_code` when observed. The handle is bound
to the caller's assigned sandbox, not to a Briquettes replica or expert session.

`br_sandbox_read_command` accepts that handle and the last acknowledged output
byte offsets. It waits briefly by default, or reads immediately with
`wait_seconds: 0`. Each page uses the existing 64 KiB output budget. Continue
reading until `status` is `exited` and `more_output` is false; inspect `exit_code`.
Interrupted reads do not consume output for another caller: reuse the last
acknowledged offsets. Output is readable text, not base64; the handle is opaque.
Native guest spool limits and truncation still apply. `unknown` means the guest
no longer retains the process, not that it finished successfully.

`br_sandbox_cancel_command` requests TERM for the recorded process group,
escalates to KILL if needed, and attempts to confirm exit. Cancelling a read or
returning a handle never cancels the command. A short per-command Bash template
merges stderr and requests TERM cleanup of ordinary background children when the
command shell exits. Deliberately detached jobs are not guaranteed cleanup.

Briquettes supplies no shell execution deadline. The pinned guest's existing default
one-hour process watchdog, concurrency limit, output limits and retention remain
in force. Sandbox expiry, suspension or guest restart can interrupt commands;
workspace persistence does not preserve native process identities or results.
Experts preserve returned handles and finish or cancel their own commands before
returning assignments. Work-item completion/cancellation deletes the entire sandbox
through the lifecycle above, which can interrupt remaining commands. There is no
separate guest-command drain, handoff lock, or automatic command completion notice.

Command/edit validation failures use readable `Error:` results or MCP tool
errors. An uncertain process start must not be blindly repeated. If a start
response is lost, a command may be running without a recoverable handle. Briquettes
keeps no command index or receipt files; report the uncertainty rather than
restarting work. No executable or private command payload is uploaded.
File listing/search retain their existing synchronous behavior and cleanup.

Git operations use the frozen repository remote. The initial demo publishes a
non-base branch only; no PR or merge is part of this contract. Sandbox
suspend/resume/delete/renewal and automatic replacement are not exposed.

All Briquettes MCP tools use the `br_` prefix to coexist with kagent's built-in
session tools and native sandbox MCP tools in ADK's flat tool registry. Briquettes
resolves the work item's shared sandbox from the owning foreman or recorded
expert conversation; native kagent
sandbox tools take an explicit sandbox ID. Deploy matching Briquettes tool names and
kagent allowlists, then use fresh conversations after rollout.

Sandbox tools resolve the caller through the owning foreman conversation or a
recorded expert conversation on a unique open work item.
Owner calls require the recorded Foreman conversation. Unrelated,
ambiguous, and completed-item associations are rejected. Foreman and Platform
tool bindings include sandbox status, file reading, listing and search. Spec, Implement, and
Review can also write, edit, and run commands.

If busy rejections exhaust expert-send retries, the read tool returns `status: "failed"` with an `error` explaining that the destination conversation is busy and this message was not accepted. The dispatch-failure notice includes the same explanation. `error` describes Briquettes dispatch, while `response` remains the expert's free-form content. This does not change retry counts or timing.

The pinned Codex harness still omits the MCP timeout override. Bounded shell
observation calls return within that client deadline; commands continue between
calls. See [the Codex boundary](development.md#codex-harness-timeout-boundary).
The upstream harness is unchanged.


## Browser task API

Briquettes exposes A2A 1.0 through the JSON-RPC binding at `POST /api/a2a`.
`GET /.well-known/agent-card.json` advertises that endpoint and streaming support.
Web, mobile, CLI and agent clients use the same message/task/context contract.
The checked-in OpenAPI contract generates routing, Go wire types/clients and
frontend TypeScript types; the pinned A2A SDK owns protocol envelopes and streams.

Supported methods are `SendMessage`, `SendStreamingMessage`, `GetTask`, `ListTasks`,
`SubscribeToTask` and `CancelTask`. Push destinations and a separate extended card
are not exposed. `configuration.returnImmediately: true` returns acceptance;
false or omitted waits for completion or an input/authentication pause. Execution
continues independently of the observation connection. Use the assigned Foreman `contextId` from work-item creation for the
first send and related interactions. Supply `taskId` when continuing a task. Task IDs
are opaque; clients must not infer provider ownership from their value.
Sender-assigned `messageId` is required and accepts an opaque value of 1–128
UTF-8 bytes. Issued task/context IDs use 1–128 ASCII letters, digits, underscores
or hyphens, starting with a letter or digit; clients should reuse issued values.

Browser tasks retain native task IDs. Expert coordination separately retains
Briquettes-owned delegation IDs and private provider references. Expert tools still return
as soon as the task is durably queued, before background provider dispatch; this
API change does not make expert dispatch synchronous. Work-item IDs identify the
shared goal and remain distinct from task and message IDs.

```json
{
  "jsonrpc": "2.0",
  "id": "send-1",
  "method": "SendMessage",
  "params": {
    "message": {
      "messageId": "input-1",
      "contextId": "assigned-foreman-context",
      "role": "ROLE_USER",
      "parts": [{"text": "Investigate worker recovery"}]
    },
    "configuration": {"returnImmediately": true}
  }
}
```

Native task/status/artifact payloads are delivered by subscriptions. Standard
states use `TASK_STATE_*` values; messages retain their own `messageId`, role,
parts and extension metadata. Structured questions use the documented kagent HITL
extension `https://kagent.dev/extensions/hitl/v1`. Answers explicitly target the
waiting task and retain the question ID. The browser presents these values as
forms; Briquettes validates correlation before forwarding a continuation. An uncertain
send is never automatically retried.

Task reads apply at most 100 history messages; list pages are at most 100 tasks.
Native transport receives and encoded output events are bounded to 16 MiB;
thought parts and Briquettes-authored internal notice messages are excluded. Task
lifecycle status remains visible. Input text/raw parts share the one-MiB decoded budget.
The complete JSON envelope has a separate 6,356,992-byte cap, allowing escaped
text and bounded metadata. Invalid requests and unsupported operations use
protocol errors; scope checks apply regardless of surface.

Configured foreman contexts accept user messages and task cancellation.
Retained expert contexts permit reads only, even after configuration changes.
Supply `X-Briquettes-Context-ID` for operations that address a task by ID. Briquettes
validates conversation and task membership before returning provider events.
Browser clients authenticate with the Briquettes browser session. HTTP 401
indicates a missing or expired session, and HTTP 403 indicates an invalid
request origin. Browser writes carry `X-Briquettes-User-ID` from the workspace shell.
HTTP 409 with `X-Briquettes-Session-Changed: true` asks an older tab to reload after
an account change. Authenticated workspace requests renew the sliding idle
deadline up to the absolute lifetime. `GET /api/auth/session` returns the user ID,
GitHub login as `name`, and `expires_at` without renewing the session.
`POST /api/auth/session` revokes the session and clears the cookie. A same-origin
sign-out of an expired session also clears the cookie. `/sign-in?returnTo=…`
provides the workspace destination to resume after GitHub login. Stream
observations end at the deadline admitted for their request and can reconnect
while the browser session remains valid.

### Optional Briquettes workspace capabilities

| Route | Behavior |
| --- | --- |
| `GET /api/repositories` | Configured repository names and URLs. |
| `POST /api/work-items` | Create a repository work item and assign its Foreman. |
| `GET /api/work-items/{id}/conversations` | Conversation summaries scoped to this work item. |
| `GET /api/work-items/{id}/conversations/{contextId}` | Work-item participant transcript, scoped by the recorded relationship. |
| `GET /api/work-items/{id}/conversations/{contextId}/tasks/{taskId}/view` | Read an individual turn within a linked conversation. |
| `GET /api/work-items` and `GET /api/work-items/{id}` | Work-item relationships, delegations and sandbox lifecycle. |
| `POST /api/work-items/{id}/cancel` | Durably request whole-work-item cancellation and cleanup. |

The Ember workspace creates work through REST, then sends and observes tasks
through A2A. Work-item links address the linked conversation and optionally one
turn under that item.

Transcript views use `TaskView` rather than calling executions messages. They
include `context_id`, a presentation status, entries, and explicit
`content_truncated`/`content_error` indicators. Views contain at most 30 tasks per
window, 100 history entries per task and 16 MiB of content per task. Opaque
`next_page_token`/`refresh_page_token` values support older and recent windows;
active tasks outside that window are discovered separately. `active_incomplete`
prevents the browser from enabling a send based on incomplete active-task data.
Question views have separate 64 KiB/32-question bounds. The frontend retains ten
windows and supports direct turn links under the conversation beyond them.

Tool entries retain an optional trimmed `tool_name`; missing/invalid names are
omitted. Tool calls/results and artifacts remain inspectable, thought parts are
excluded, and missing provider timestamps are not invented.

`CancelTask` addresses one execution; it does not complete or clean up the work
item. Whole-work-item cancellation durably records `cancellation_requested`, then
rejects new work and drains dispatch/cleans up conversations and the sandbox.
Acknowledgment and settled cleanup remain distinct, and unreachable provider work
may remain running. Completed items reject cancellation; canceled items are
idempotent. Completion wins only if recorded before cancellation intent.

### Inspecting tool activity in the web feed

Tool panels display labeled arguments and results. Command output and file text
preserve line breaks, indentation and tabs; long lines wrap inside scrollable text
blocks. Text blocks have copy controls. Nested MCP text responses and shell command
receipts are unpacked for inspection, including output, status, exit code and
continuation offsets. Original payloads remain available under **Raw payload**;
incomplete or unrecognized payloads remain inspectable as text.

**Expand all tools** and **Collapse all tools** apply to the loaded transcript and
save the default for subsequent tool entries and visits in this browser's local
storage. Individual panels can be opened or closed independently. Raw payloads
remain a separate disclosure. If local storage is unavailable, the controls still
work for the current view.

Readable formatting cannot recover omitted content. The native-history request
retains only the latest 100 messages per turn, and specific-message reads use the
same history bound. This provider history bound is separate from the 16 MiB display
limit and does not currently set `content_truncated`. Thought parts are excluded.
Shell output may require subsequent `br_sandbox_read_command` pages; file reads
may require offsets or encounter the per-line limit described above. Only results
actually returned by tools and retained by the provider can appear in the feed.

## Chart tool configuration

The chart supplies the role tool bindings described here. Shared
`agentTemplateDefaults.additionalTools` and per-template
`agentTemplates.<key>.additionalTools` extend those defaults with native MCP or
subagent bindings. Duplicate MCP server bindings union their explicit tool names;
conflicting options or all-tools/allowlist combinations fail rendering.
`agentTemplates.<key>.spec.tools` is an explicit replacement of the base list;
shared and local additions still apply. Preserve the tools required by the
selected prompt and workflow. Chart configuration does not expand Briquettes's caller
authorization rules. See the
[chart guide](../charts/briquettes/README.md#mcp-registrations-and-tools).

## Agent catalogue reads

Every authenticated Workspace User can read the catalogue in Briquettes's configured
namespace. Browser credentials and identity checks match the other Workspace
reads. There is no client-supplied namespace and no machine catalogue endpoint.

- `GET /api/agents` returns `agents` summaries, active by default.
  `archived=true` additionally includes archived identities. A summary contains
  the Agent ID, deployed name, description, archival and readiness state, harness,
  provider and model. The declared model name is retained if unresolved.
- `GET /api/agents/{id}` reads one resource UID (UUID), including archived
  Agents; an unknown or out-of-namespace identity returns 404 and a malformed
  UUID returns 400. The profile includes current instructions, supporting prompt
  sources, configured skills, tool selections/discovery, subagents and explicit
  additional egress policies.

Declared capability and prompt source names remain present when `available` is
false. `configuration_available` distinguishes unavailable Agent configuration
from an empty configured selection. An all-tools binding includes future
advertisements even when its current tool list is empty. Policy headers are names
only. The profile reports independent health notices using stable Agent-domain
codes and whether a previous revision was prepared. Namespaces, resource kinds,
internal template and runtime identifiers, raw provider diagnostics, generations
and revision identifiers stay inside Briquettes. Reads never contact providers or
mutate catalogue state. See the OpenAPI contract for the complete field definitions.
