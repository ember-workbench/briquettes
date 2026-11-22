# Work-item and tool contracts

The read-only REST contract lives in [OpenAPI](../api/openapi.yaml). Go wire
types, interfaces, routing, and clients are generated into `pkg/briquettesapi`;
domain models remain independent of generated transports.

## Briquettes tools

| Tool | Input | Output | Exposure |
| --- | --- | --- | --- |
| `br_create_work_item` | `title`, `description`, `repository` | `work_item_id` | Foreman |
| `br_find_work_items` | None | All retained `items` | Foreman |
| `br_get_work_item` | None | Current conversation's current/retained item | Foreman |
| `br_send_triage_message` | `message`, optional `request_id` | `request_id` | Foreman |
| `br_get_triage_response` | `request_id` | `status`, available `response` | Foreman |
| `br_send_research_message` | `message`, optional `request_id` | `request_id` | Foreman |
| `br_get_research_response` | `request_id` | `status`, available `response` | Foreman |
| `br_send_spec_message` | `message`, optional `request_id` | `request_id` | Foreman |
| `br_get_spec_response` | `request_id` | `status`, available `response` | Foreman |
| `br_send_implement_message` | `message`, optional `request_id` | `request_id` | Foreman |
| `br_get_implement_response` | `request_id` | `status`, available `response` | Foreman |
| `br_send_review_message` | `message`, optional `request_id` | `request_id` | Foreman |
| `br_get_review_response` | `request_id` | `status`, available `response` | Foreman |
| `br_complete_work_item` | `summary` | Full completed item | Foreman |
| `br_request_sandbox` | None | `status`, optional `error` | Foreman |
| `br_get_sandbox` | None | `status`, optional `expires_at`, `error` | Experts |
| `br_read_sandbox_file` | `path`, optional `offset`, `limit` | Numbered `text`, optional `next_offset` | Experts |
| `br_write_sandbox_file` | `path`, `data_base64`, optional decimal `mode` | `bytes_written` | Experts |
| `br_start_sandbox_process` | `command` argv, optional `cwd`, `env` | `process_id`, `state`, optional `exit_code` | Experts |
| `br_get_sandbox_process` / `br_kill_sandbox_process` | `process_id` | Process state, optional exit code | Experts |
| `br_read_sandbox_outputs` | `process_id`, optional stdout/stderr offsets | Base64 outputs, next offsets, `truncated` | Experts |

No expert has work-item or peer-messaging tools. Experts receive the context the
foreman chooses to send, without automatic ticket, repository, or result-schema
injection.

Tools use stateless Streamable HTTP at `/mcp`. Authored input schemas live in
[`internal/mcpserver/schemas`](../internal/mcpserver/schemas/) as separate JSON
files. The MCP SDK generates output schemas from the tool response types. Expert
answers have no business-result JSON Schema: only explicit work-item commands
validate changes to application state.

The five expert roles are triage, researcher, spec, implement, and review. Their sandbox tools permit repository inspection, file changes and command
execution after preparation; session-specific external integrations remain
separate. There is no
required stage sequence, artifact lifecycle, or approval gate in this milestone.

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
is frozen at creation. Researcher uses the `research` tool stem and the
`researcher` configuration key.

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

## Stored record and completion

Each item retains ticket fields, repository, creation `caller`, one `foreman`
actor/session binding, and `experts`. Each expert entry contains `session_id`
and ordered `requests`. Each entry contains the Briquettes-owned `request_id` and its
`caller`. Before the expert session is created, `session_id` is empty. Provider
references and dispatch outcomes are private workflow state. Kagent keeps its
answers and conversation histories.

MCP reads and completion resolve the item from the caller's conversation; neither
accepts a work-item ID. Both verify the recorded foreman actor and session.
Listing still returns all retained items, and REST detail reads remain ID-based.

Completion requires a nonblank bounded summary for that conversation's item.
It has no issue, PR, approval, or artifact prerequisite. It records a separate
completion summary/caller and returns the full item. It closes the item workflow
after request and notice delivery operations settle. Equal summaries return recorded state; conflicting summaries fail,
including after workflow closure while retained. The foreman conversation can
continue.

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
bounded to 2 MiB so a 1 MiB file fits after base64 encoding. Titles and completion summaries
are bounded to 16 KiB; descriptions to 1 MiB; response handles to 1 KiB.
Application identifiers use the bounded identifier syntax. JWT extraction is
bounded to 16 KiB. No invocation budget or generic future lifecycle is imposed.

## Sandbox preparation and tools

Repository configuration may contain `sandbox: {namespace, template}`. The
binding and configured repository are frozen for the item. `br_request_sandbox()`
requires its recorded foreman and an open item, and fails before I/O if no
template is configured. It accepts no selection arguments and returns promptly.
Its statuses are `preparing`, `ready`, and `failed`. Repeated requests observe
the same preparation, including failures, rather than replacing the sandbox.

The optional public `sandbox` summary has `status`, optional `expires_at`, and
optional bounded `error`. Raw sandbox/request/clone identifiers remain private.
`br_get_sandbox` reports status for an associated foreman or expert conversation;
it can additionally report `expired` from live state. File and process operations
require a ready unexpired sandbox and an open item. Every recorded expert on the item shares its files and processes.
No process ownership registry or writer lock restricts their coordination.

Relative file paths and omitted process `cwd` resolve to the prepared checkout.
Absolute paths are within the sandbox; paths do not create an OS isolation
boundary. Commands use an argv array; shell expressions require an explicit
shell invocation. Process handles are opaque and scoped by the resolved sandbox.
They do not survive guest restart. A failed start is uncertain and must not be
blindly repeated. Killing requests a signal; inspect process state to confirm exit.

File writes replace the whole file with up to 1 MiB decoded base64, using optional
Unix permission bits. Interrupted writes may be partial. Text reads return up to
2,000 numbered lines or 32 KiB, cutting lines above 2,000 bytes; `next_offset`
continues the page. Image/binary reads are unsupported. Output reads return up
to 1 MiB combined base64 stdout/stderr and continuation byte offsets; they do not
wait for completion. Runtime/process enums are normalized into application
states. No native provider fields are needed in agent calls.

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

Sandbox tools resolve the caller through the owning foreman conversation or a recorded expert conversation on a unique open work item. Owner calls also require the recorded foreman actor identity. Unrelated, ambiguous, and completed-item associations are rejected. Foreman tool bindings include sandbox status and file reading; writes and process execution remain delegated to experts.

If busy rejections exhaust expert-send retries, the read tool returns `status: "failed"` with an `error` explaining that the destination conversation is busy and this message was not accepted. The dispatch-failure notice includes the same explanation. `error` describes Briquettes dispatch, while `response` remains the expert's free-form content. This does not change retry counts or timing.
