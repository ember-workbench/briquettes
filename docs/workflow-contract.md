# Work-item and tool contracts

The REST contract lives in [OpenAPI](../api/openapi.yaml). Go wire
types, interfaces, routing, and clients are generated into `pkg/briquettesapi`;
domain models remain independent of generated transports.

## Briquettes tools

| Tool | Input | Output | Exposure |
| --- | --- | --- | --- |
| `br_list_repositories` | Empty object | `repositories` array of `name`/`url` only, sorted by name (empty: `[]`) | Foreman |
| `br_create_work_item` | `title`, `description`, `repository` | `work_item_id` | Foreman |
| `br_find_work_items` | None | All retained `items` | Foreman |
| `br_get_work_item` | None | Current conversation's current/retained item | Foreman |
| `br_send_spec_message` | `message`, optional `request_id` | `request_id` | Foreman |
| `br_get_spec_response` | `request_id` | `status`, available `response` | Foreman |
| `br_send_implement_message` | `message`, optional `request_id` | `request_id` | Foreman |
| `br_get_implement_response` | `request_id` | `status`, available `response` | Foreman |
| `br_send_review_message` | `message`, optional `request_id` | `request_id` | Foreman |
| `br_get_review_response` | `request_id` | `status`, available `response` | Foreman |
| `br_send_platform_message` | `message`, optional `request_id` | `request_id` | Foreman |
| `br_get_platform_response` | `request_id` | `status`, available `response` | Foreman |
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

Creation requires a configured repository name and freezes its name, URL, and
base branch. Briquettes binds the caller's actor/session identity
automatically. One foreman conversation owns one work item. Equal creation
retries return the same item; conflicting ticket fields fail. The foreman
creates the item before messaging an expert. An absent item produces a
validation error before dispatch.

The repository stays on the item. Sending an expert message does not
automatically include it. The foreman supplies any relevant repository context
in message text.

## Messaging and responses

Sending returns Briquettes's `request_id` when Temporal records the queued request.
Dispatch runs in the background and records the accepted provider references
privately. Each expert keeps a continuing session on the work item. Its binding
is frozen at creation.

Use the matching read tool with the request ID from the send result or the
[notice](events.md). The ID must belong to the selected expert on the caller's
work item. The read tool returns one of these statuses:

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
task's answer, excluding tool/thought parts, rather than returning the entire
session. Native input/authentication continuation is not implemented by these
tool pairs. Transport failures and missing/mismatched references are errors. A
response does not automatically change or complete a ticket.

## Stored record, completion and cancellation

The publication skill includes a visible `Briquettes-Work-Item: <work-item-id>`
line in PR bodies, using the exact Briquettes work-item ID. This links a PR back to
the retained work item and its expert references. Branch-only handoffs include
the same ID. This is an agent publication convention; Briquettes does not validate PR
bodies or require PR metadata for work-item completion.

Each item retains ticket fields, repository, creation `caller`, one `foreman`
actor/session binding, and `experts`. Each expert entry contains `session_id`
and ordered `requests`. Each entry contains the Briquettes-owned `request_id` and its
`caller`. Before the expert session is created, `session_id` is empty. Provider
references and dispatch outcomes are private workflow state. Kagent keeps its
answers and conversation histories.

MCP reads and completion resolve the item from the caller's conversation; neither
accepts a work-item ID. Both verify the recorded foreman actor and session.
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
workflow owns that check. Completion records a separate
completion summary/caller and returns the full item while sandbox cleanup may be
pending. The item workflow closes after request and notice delivery operations
settle and the bounded sandbox cleanup finishes. Equal summaries return recorded state; conflicting summaries fail,
including after workflow closure while retained. The foreman conversation can
continue.

Canceling the item workflow in Temporal sets its retained work-item status to
`canceled`. It stops queued messages, pending notice delivery and sandbox
preparation. In-flight expert and notice sends are allowed to settle before
cleanup cancels active requests in every recorded conversation, including the
foreman conversation. Requests awaiting input or authentication are included.
Completed requests and conversation history remain. The kagent adapter maps these
requests to A2A tasks and uses the provider listing and cancellation operations.
Canceled items reject new messages, completion and sandbox access; retained reads
remain available. Both completion and cancellation also clean up the owned sandbox
as described below; completion does not cancel conversation requests.

Conversation cleanup runs concurrently, with up to three attempts per session within
one minute; each attempt is limited to 30 seconds. The provider adapter cancels each bounded
page concurrently so a slow task does not block its peers. Dispatch draining has a
two-minute bound. Cleanup failures appear in logs and activity history and do not
change the Canceled workflow result. The item status does not guarantee an
unavailable provider has stopped. Tasks started externally after cleanup are
outside the cancellation sweep. Temporal **Terminate** bypasses cleanup. The operator API exposes graceful work-item cancellation with
`POST /api/work-items/{id}/cancel`; no MCP cancellation tool is exposed.

## Attribution and reads

Caller attribution contains `actor_id`, `actor_name`, `session_id`, and optional
`issuer` and `subject`. The JWT adapter derives the session from the pinned
provider's `session-<UUID>` actor name, preserving actor identity fields.
Provider scope remains inside that adapter. Missing/malformed required identity
fails before application operations. JWT verification and role authorization
remain deferred; allowlists determine which agents receive tools. Raw tokens and
full claim payloads are not retained or logged.

`GET /api/work-items` returns all retained items as `{"items":[...]}`. `GET
/api/work-items/{id}` returns current or retained completed state. Visibility is
eventually consistent; get by ID is the immediate read-after-create path. REST
reads return 200, invalid detail IDs 400, missing/expired items 404, and
unavailable coordination 503. REST creation and callbacks are absent.

Message/answer and REST HTTP body limits are 1 MiB. MCP request envelopes are
bounded to 2 MiB. Tool arguments are also bounded to 2 MiB. Titles and completion summaries
are bounded to 16 KiB; descriptions to 1 MiB; response handles to 1 KiB.
Application identifiers use the bounded identifier syntax. JWT extraction is
bounded to 16 KiB. No invocation budget or generic future lifecycle is imposed.

## Sandbox preparation and tools

Repository configuration may contain `sandbox: {namespace, template}`. The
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
Previously closed workflows are not reopened for retrospective cleanup.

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

Expert send tools accept optional `request_id`. Omit it to create a new task; supply a previously returned handle to continue that request on its original A2A task and conversation. Continuations return the original handle. Unknown or wrong-expert handles are rejected. Briquettes checks native state before sending and never reopens terminal tasks. An INPUT_REQUIRED question comes from the current status message; it is not replaced by an earlier artifact. Results remain free-form.

Sandbox tools resolve the caller through the owning foreman conversation or a
recorded expert conversation on a unique open work item.
Owner calls also require the recorded foreman actor identity. Unrelated,
ambiguous, and completed-item associations are rejected. Foreman and Platform
tool bindings include sandbox status, file reading, listing and search. Spec, Implement, and
Review can also write, edit, and run commands.

If busy rejections exhaust expert-send retries, the read tool returns `status: "failed"` with an `error` explaining that the destination conversation is busy and this message was not accepted. The dispatch-failure notice includes the same explanation. `error` describes Briquettes dispatch, while `response` remains the expert's free-form content. This does not change retry counts or timing.

The pinned Codex harness still omits the MCP timeout override. Bounded shell
observation calls return within that client deadline; commands continue between
calls. See [the Codex boundary](development.md#codex-harness-timeout-boundary).
The upstream harness is unchanged.


## Operator conversation API

These contracts are client-independent. React, native apps, or other clients use
Briquettes rather than contacting provider sessions directly. A submitted message is
Briquettes’s unit of work and maps directly to an A2A task inside the adapter; no
separate public task model is introduced. The checked-in OpenAPI contract generates
Go transport types/server/client and frontend TypeScript types.

| Route | Behavior |
| --- | --- |
| `GET /api/conversations` | Latest foreman conversation window, even before work exists. |
| `POST /api/conversations` | Create a named conversation using `request_id` and `name`; equal creation retries recover the same session. |
| `GET /api/conversations/{id}` | Scoped metadata, recent messages, active messages outside that window, and bounded response history. |
| `POST /api/conversations/{id}/messages` | Submit `request_id` and `text`; HTTP 202 acknowledges an accepted message, not completion. |
| `GET /api/conversations/{id}/messages/{messageId}` | Read one message and its response history independently of pagination. |
| `GET /api/conversations/{id}/messages/{messageId}/events` | Observe message lifecycle/content changes as SSE. |
| `POST /api/work-items/{id}/cancel` | Durably record cancellation intent and start the existing cleanup path; HTTP 202 returns `cancellation_requested`. |

Clients do not supply A2A task IDs or negotiate provider extensions. Briquettes selects
a pending message for a plain reply. A correlated question reply uses
`answer: {question_id, answers}`, where `answers` is an ordered array of string
selections per question. The adapter validates the native question and constructs
the typed HITL response. An optional `in_reply_to` selects a specific nonterminal
message when needed; it is an opaque Briquettes message handle. Multiple ambiguous
pending messages are rejected rather than routed speculatively. Sends are never
automatically retried after uncertain acceptance.

Conversation/message windows contain at most 30 records. `next_page_token` loads
older records; `refresh_page_token` refreshes the recent window. Cursors are opaque
Briquettes values, not instructions to decode provider pagination. The pinned provider
lists oldest first: Briquettes scans metadata with bounded memory to locate the latest
window, and refresh cursors start near that window. It does not repeatedly download
old transcripts. Newest conversations are listed first; message transcript entries
are merged by native timeline positions, keeping ties and unknown positions stable.

Each message includes up to 100 recent native transcript entries. Window excerpts
permit up to 16 MiB per turn, including specific message reads and active messages
outside the current window, with `content_truncated` explicitly indicating
shortened content. Operator-authored message input remains capped at 1 MiB.
Oversized or unavailable content does not make the entire window unreadable: `content_error`
identifies content that could not be read. Artifacts/tool output share these limits;
thought parts are excluded. Tool entries expose an optional `tool_name`, normalized
by the provider adapter with surrounding whitespace removed. Missing, blank, or
non-string provider names are omitted. The name is independent of the inspectable
`text` payload, including when that payload is truncated. The transcript summary
retains the category: `Tool Activity - <tool name>` when named, or `Tool Activity`
when `tool_name` is absent. Metadata reads omit artifacts/history. The native
transport receive budget is separately bounded to 16 MiB.

Nonterminal messages are also discovered independently of the history window,
covering queued, working, input-required, and authentication-required states.
There are up to 30 summaries per state; `active_incomplete` makes an incomplete
active set explicit.
The browser will not enable a new send based on an incomplete set. Question
payloads have separate 64 KiB/32-question display limits. The frontend keeps at most
ten history windows; specific retained message links remain readable beyond them.

Message states are `submitted`, `working`, `input_required`, `auth_required`,
`completed`, `canceled`, `failed`, `rejected`, and `unspecified`. They are Briquettes
message lifecycle states normalized at the adapter. Provider timestamps are
optional, never invented. Input requiring an unsupported action is identified by
`input_unsupported`; this increment implements correlated user questions, not a
new provider authentication or tool-approval workflow.

Configured foreman sessions accept operator messages. Expert reads require a
retained work-item association and remain read-only even when provider bindings
change or overlap. Current configuration rejects a shared foreman/expert binding.
Clients following a work item can pass `work_item_id` on conversation/message/event
reads for a direct authoritative membership check. UI expert links include it.
Otherwise Briquettes uses the foreman’s deterministic item ID or lightweight Temporal
visibility association metadata, querying only the matching workflow. The new
workflow publishes those associations as memo; work-item-scoped reads also support
retained items without that metadata. Scope checks do not authenticate the user;
all-creators foreman discovery follows the existing trusted-operator policy.

Invalid inputs, ambiguous replies, and completed-item cancellation return 400;
missing scoped resources return 404; unavailable provider/coordination returns 503.
Identifiers use 1–128 ASCII characters matching `[a-zA-Z0-9][a-zA-Z0-9_-]*`.
The 1 MiB HTTP request limit applies to the complete JSON envelope, including
structured answers. Inspect history before explicitly retrying an uncertain send.

`cancellation_requested` on a work item is durable server state, visible to every
client. An accepted workflow update records intent; the workflow then rejects new
work and runs its existing dispatch draining/conversation cleanup before closing
with a cancellation result. API-process or browser loss cannot strand an intent
between acknowledgment and a separate cancellation RPC. Existing external Temporal
Cancel operations still use the same cleanup. Completion wins only if recorded
before cancellation intent. Canceled items are idempotent; completed items reject
cancellation. Canceled state preserves the previously documented provider-cleanup
limitations and does not guarantee that an unreachable agent has stopped.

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
