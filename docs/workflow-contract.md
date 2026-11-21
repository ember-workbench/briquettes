# Work-item and tool contracts

The read-only REST contract lives in [OpenAPI](../api/openapi.yaml). Go wire
types, interfaces, routing, and clients are generated into `pkg/briquettesapi`;
domain models remain independent of generated transports.

## Briquettes tools

| Tool | Input | Output | Exposure |
| --- | --- | --- | --- |
| `create_work_item` | `title`, `description`, `repository` | `work_item_id` | Foreman |
| `find_work_items` | None | All retained `items` | Foreman |
| `get_work_item` | None | Current conversation's current/retained item | Foreman |
| `send_triage_message` | `message` | `response_id` | Foreman |
| `get_triage_response` | `response_id` | `status`, available `response` | Foreman |
| `send_research_message` | `message` | `response_id` | Foreman |
| `get_research_response` | `response_id` | `status`, available `response` | Foreman |
| `send_spec_message` | `message` | `response_id` | Foreman |
| `get_spec_response` | `response_id` | `status`, available `response` | Foreman |
| `send_implement_message` | `message` | `response_id` | Foreman |
| `get_implement_response` | `response_id` | `status`, available `response` | Foreman |
| `send_review_message` | `message` | `response_id` | Foreman |
| `get_review_response` | `response_id` | `status`, available `response` | Foreman |
| `complete_work_item` | `summary` | Full completed item | Foreman |

No expert has work-item or peer-messaging tools. Experts receive the context the
foreman chooses to send, without automatic ticket, repository, or result-schema
injection.

Tools use stateless Streamable HTTP at `/mcp`. Authored input schemas live in
[`internal/mcpserver/schemas`](../internal/mcpserver/schemas/) as separate JSON
files. The MCP SDK generates output schemas from the tool response types. Expert
answers have no business-result JSON Schema: only explicit work-item commands
validate changes to application state.

The five expert roles are triage, researcher, spec, implement, and review. Their
initial prompts support discussion of supplied context only; they do not grant
repository access, code execution, or external integrations. There is no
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

Sending returns after kagent accepts the message and its session/task references
are recorded on the work item. `response_id` identifies the response being
awaited; its opaque value reuses the accepted kagent task ID. Session routing is
managed internally, with one continuing session per expert on each work item.
All five expert bindings are frozen at creation; deployment configuration
changes do not redirect existing conversations. Researcher uses the `research`
tool stem and the `researcher` role/configuration key.

Response retrieval selects that exact task under the chosen expert on the
caller's item. It never starts another task. Use the read tool corresponding to
the send tool; a handle absent from that expert's recorded tasks is an error.
Task IDs may overlap across agents, so routing also uses the retained expert
target and conversation. The foreman polls while status is pending. It returns
one of these statuses:

| Status | Meaning |
| --- | --- |
| `pending` | Awaiting execution or still working |
| `completed` | Final answer available in `response` |
| `failed` | Expert execution failed |
| `canceled` | Task canceled |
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
and ordered `tasks`; each task entry contains `task_id` and its sending
`caller`. Task status, answers, and conversation histories remain in kagent.
There is no separate flat task history or transcript copy on the work item.

MCP reads and completion resolve the item from the caller's conversation; neither
accepts a work-item ID. Both verify the recorded foreman actor and session.
Listing still returns all retained items, and REST detail reads remain ID-based.

Completion requires a nonblank bounded summary for that conversation's item.
It has no issue, PR, approval, or artifact prerequisite. It records a separate
completion summary/caller and returns the full item. It closes the item workflow
after accepted handlers finish. Equal summaries return recorded state; conflicting summaries fail,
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

Message/answer and HTTP body limits are 1 MiB. Titles and completion summaries
are bounded to 16 KiB; descriptions to 1 MiB; response handles to 1 KiB.
Application identifiers use the bounded identifier syntax. JWT extraction is
bounded to 16 KiB. No invocation budget or generic future lifecycle is imposed.
