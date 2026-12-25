# Work item and tool contracts

The [OpenAPI contract](../api/openapi.yaml) defines REST routes, wire types, and
field constraints. This guide describes the behavior that Briquettes guarantees.

## Briquettes tools

Briquettes registers tools with the `br_` prefix through stateless MCP Streamable HTTP
at `/mcp`. The [tool definitions](../internal/mcpserver/) give the tool names,
arguments, limits, descriptions, and result schemas. File and command tools
return MCP text content. Expert answers are free-form text.

See the [chart guide](../charts/briquettes/README.md#agent-resources)
for tool bindings. Provider sessions retain their prepared configuration. Create
new conversations to use changed bindings.
Briquettes resolves a work item from the authenticated agent's recorded conversation.
Work item tools do not accept a work item ID. Delegation, completion, and sandbox
creation require the owning Foreman. Sandbox file and process operations require
an open work item and a recorded participant. The caller must also have the
necessary tool binding.

## Creation and ownership

Users can manage teams and repository assignments through the Workspace. Each repository can select one Agent team and one sandbox template. Several repositories can share these resources.
Briquettes retains repository identity through GitHub renames and access changes.
The repository catalogue updates at startup and every hour. Failed scans keep
the last successful data. A complete scan publishes all pages in one transaction.

A team has one Foreman and zero or more additional Experts. Briquettes retains
archived teams and their members. Remove all repository assignments before
archiving a team. Team and assignment changes require their current resource
version. Both repository selections use the same assignment version. Stale changes return a conflict.

An authenticated User creates a work item with the repository ID. Briquettes checks
that the repository is available, has an active team without validation errors, and has an active sandbox template.
Capability warnings and Agent or sandbox template readiness do not prevent creation.
Briquettes reserves the repository, default branch, sandbox template, and team in
one transaction. The assignment retains Agent IDs, names, and descriptions from the Agent profiles.
It also retains the sandbox template ID and name. Assignment changes apply to new work items.

Briquettes creates the Foreman conversation. The provider must return the assigned
Agent UUID and a prepared revision before Briquettes records the binding.
A replacement Agent with the same name cannot take over an assignment.

A successful creation returns HTTP 201, the work item with its Foreman context
ID, and a `Location` header. The client can then send the first A2A message.
If creation succeeds but the response is lost, retry with the same `request_id`
and fields. Briquettes returns the original assignment and conversation even if the
configuration changed. The request ID is unique to the caller. Reuse with different
fields returns HTTP 409.

## Messaging and responses

Each expert can have one conversation for an assigned work item. Briquettes creates
it when the expert first receives a request. The `expert_id` is
the deployed Agent name in the saved team. Briquettes checks the assigned Agent UUID
before it links a new expert conversation. If the identity does not match, the
delegation fails without sending the message. Briquettes reuses existing links.

`br_send_expert_message` returns `delegation_id` after Briquettes saves the request
and queues dispatch. The worker sends the message later. Briquettes keeps the
provider task reference private. The message contains only the context that the
Foreman supplies. Briquettes does not add repository content or a result schema.

A message without `delegation_id` starts a new delegation. A message with an
existing delegation ID and the same expert ID continues the original task.
Briquettes checks that the provider accepted that task and that its state permits
continuation. A terminal task cannot continue.

`br_get_expert_response` reads the state and available answer for a delegation
on the caller's work item. Briquettes reports the following statuses.

| Status | Meaning |
| --- | --- |
| `pending` | The request is queued or the expert is still working. |
| `completed` | The final answer is available. |
| `failed` | Dispatch or execution failed. |
| `dispatch_unconfirmed` | The expert may have started, but Briquettes could not confirm dispatch. |
| `canceled` | The request was canceled. |
| `rejected` | The expert rejected the request. |
| `needs_input` | The task needs more input. |
| `needs_authentication` | The task needs authentication. |

The `response` field contains the expert's text or current question when
available. Briquettes excludes tool and thought parts. The optional `error` field
explains a dispatch failure. The destination can reject a send because it is busy. If all retries fail,
the error explains that the destination did not accept the message. Transport
failures and missing or incorrect references return errors.

Reading an answer does not change the work item. See
[response notifications](events.md) for delivery of notices.

## Stored record, completion and cancellation

Work item reads show the saved repository and assignment, conversations,
delegation IDs, and any closure text. Provider task references and dispatch
records stay private. The provider keeps the answer and execution history.
The work item response does not include actor identities.

Authorized Workspace users can complete or cancel an open work item from its
status control. A completion summary or cancellation message is optional. Briquettes
records the authenticated user, the closure time, and the outcome. The command
acknowledges the request. The Workspace reads the saved outcome and text separately.

Only the assigned Foreman can use the completion tool. The tool requires a
nonblank summary and returns the completed item. Briquettes does not check whether a
pull request was merged. Completion of an Expert task does not close a work item.

Briquettes keeps the first closure. A browser retry of the same outcome succeeds if
the text is absent or matches the saved text. A different outcome or different
nonblank text causes a conflict. The Foreman tool requires identical text on retry.

A closed item stops accepting new Expert messages and sandbox requests. For
cancellation, Briquettes waits for active sends to settle. Then it requests
cancellation of active tasks, including tasks that wait for input or authentication.
Completed tasks and conversation history remain available. Users can still send
messages to the Foreman conversation. These messages leave the item closed.

Completion and cancellation schedule sandbox deletion. Completion does not
cancel conversation tasks. Cleanup failures do not change the work item outcome.
An unavailable provider can leave active tasks. See
[storage and recovery](operations.md#work-item-cancellation)
for cleanup and retry behavior.

## Identity and reads

Workspace REST and A2A requests require a valid browser session. MCP and
response callbacks require signed agent or webhook credentials. Briquettes checks agent identity and
conversation membership against the saved team. The provider token and claims
stay within authentication. See [request middleware](how-it-works.md#request-middleware).

The work item collection returns all retained items with a recorded Foreman
conversation. REST detail reads use the work item ID. Creation and completion
save changes before Briquettes reads the response view. If that read fails, the
change remains committed.

## Sandbox preparation and tools

Briquettes uses the saved sandbox template and default branch. It resolves the
current clone URL by repository ID before preparation.
Before allocation, Briquettes checks the retained template identity against the catalogue. A confirmed deletion or replacement prevents allocation.
kagent selects the latest successful template revision and determines preparation eligibility.
The provider accepts a template name, so a replacement can occur between the catalogue check and allocation.
`br_request_sandbox` returns before preparation completes. Repeated requests return the same result, including a
failure. They do not create another sandbox.

The work item includes the retained `sandbox_template` selection. It includes a `sandbox` summary after the first sandbox request.
It reports the following lifecycle statuses.

| Status | Meaning |
| --- | --- |
| `preparing` | Briquettes is creating the sandbox or cloning the repository. |
| `prepared` | Preparation succeeded. |
| `deleting` | Briquettes is finishing preparation or deleting the sandbox after closure. |
| `deleted` | The provider confirmed deletion or absence. |
| `error` | Preparation, expiry, or deletion failed. |

The summary can also include expiry and a public error description. Provider
IDs stay private. Closing the item moves its sandbox to `deleting`. A late
preparation result cannot change that status back to `prepared`. Only confirmation
of deletion or absence changes it to `deleted`. A cleanup error preserves the
closed work item and its summary. See
[sandbox recovery](operations.md#sandbox-preparation) for
retry limits and expiry.

`br_get_sandbox` checks live availability for the associated conversation.
It reports status `error` if the runtime has expired or is unavailable.
If the provider read itself fails, the tool returns an error. File and process
operations require a prepared, unexpired sandbox and an open work item. All
assigned experts share its checkout. Briquettes has no per-expert file lock.

Sandbox file and command calls operate inside the guest. Relative paths and the
shell working directory start at `/data/workspace/repository`. Absolute paths
refer to guest paths. Native file transfers enforce the guest root.
The agent's local tools access its own runtime filesystem.

### File and command behavior

See the [tool descriptions](../internal/mcpserver/descriptions/) for file read and
edit behavior, command handles, output fields, and limits.

Shared files have no writer lock. Interrupted writes can leave partial content.
Shell commands can continue after a tool call returns. Handles let callers read
output or cancel commands through any Briquettes replica. Ending an observation does
not stop the command.

A lost start response can leave a running command without a handle. Briquettes has
no command index for recovery. An automatic repeat can start a duplicate command.
Guest expiry or restart can interrupt commands or remove their results. Closing
the work item prevents new access and schedules deletion of the sandbox.
Deletion can interrupt operations that are still in progress.

See [sandbox recovery](operations.md#local-style-sandbox-tools).

## Browser task API

Briquettes exposes A2A 1.0 JSON-RPC at `POST /api/a2a`. The agent card at
`GET /.well-known/agent-card.json` advertises this endpoint and streaming support.
All clients use the same message, task, and context contract.

Briquettes supports `SendMessage`, `SendStreamingMessage`, `GetTask`, `ListTasks`,
`SubscribeToTask`, and `CancelTask`. With `configuration.returnImmediately: true`,
a send returns after acceptance. With false or no value, it waits until the task
finishes or needs input or authentication. Closing the connection does not stop
execution. Push destinations and the extended agent card are unavailable.

Use the Foreman `contextId` from work item creation to send the first message.
Include a sender-assigned `messageId` of 1 to 128 UTF-8 bytes for each message. To continue a task,
include its `taskId`. Treat issued identifiers as opaque values.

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

Structured questions use the kagent extension `https://kagent.dev/extensions/hitl/v1`.
An answer must target the waiting task and contain the matching question ID.
Briquettes checks these values before it sends the continuation. Clients must not
automatically repeat a send if acceptance is uncertain. See
[task subscriptions](events.md#browser-task-subscriptions) to recover stream state.

The task history and list page limits are 100 messages per task and 100 tasks
per list page. Native event payloads have a 16 MiB limit. Input text and raw parts
share a one MiB decoded size limit. The JSON envelope has a separate limit to
allow escaped text and metadata. See the
[server limits](../internal/server/server.go) for HTTP body limits, including the
separate budget for work item creation.

Briquettes permits access only to conversations with recorded work item links.
Foreman conversations accept user messages and task cancellation. Expert
conversations permit reads only, even if configuration changes. Send
`X-Briquettes-Context-ID` for operations on an existing task ID. Briquettes checks task
membership before it returns provider events.

### Browser authentication

Use the Briquettes session cookie to authenticate browser API requests. The default
session expires eight hours after sign-in or after 30 minutes of inactivity.
Authenticated workspace requests renew the idle deadline up to the absolute
expiry. Background workspace polling counts as activity. Stream requests keep
the deadline that applies when the request starts.

Use `GET /api/auth/session` for the current identity and expiry. This read does
not extend the deadline. `POST /api/auth/session` revokes the session and clears
the cookie. A same-origin sign-out also clears an expired cookie.

Browser writes include `X-Briquettes-User-ID` from the workspace shell. HTTP 401
indicates a missing or expired session. HTTP 403 indicates an invalid request
origin. HTTP 409 with `X-Briquettes-Session-Changed: true` indicates that the tab
must reload after a user change. `/sign-in?returnTo=…` gives the workspace
destination after login.

### Optional Briquettes workspace capabilities

See [OpenAPI](../api/openapi.yaml) for the repository, work item, conversation,
and task view routes. Work item links and conversation reads use the recorded
relationships. The workspace uses REST to create work items and A2A to interact
with tasks.

A `TaskView` includes the context ID, display status, transcript entries, and
`content_truncated` and `content_error` indicators. Conversation views contain
up to 30 tasks per window. Each task view contains up to 100 history messages
and 16 MiB of content. The native message history limit alone does not set
`content_truncated`. Briquettes excludes thought parts and internal notices.

Use opaque `next_page_token` and `refresh_page_token` values to read older and
recent windows. Active tasks can appear outside the history window.
`active_incomplete` indicates that the active-task data is incomplete. A client
must check this before it permits a new send. Question views have separate
limits of 64 KiB and 32 questions. Tool entries can include `tool_name`.
Briquettes does not make up missing tool names or timestamps.

`CancelTask` cancels one task. The work item remains open until it closes through
the work item contract. See
[completion and cancellation](#stored-record-completion-and-cancellation).

## Agent catalogue reads

Authenticated users can read the Agent catalogue in Briquettes's configured
namespace. The API has no client-supplied namespace. `GET /api/agents` lists active
Agents by default. Set `archived=true` to include archived Agents.
`GET /api/agents/{id}` reads one Agent by its resource UUID, including archived
Agents. An unknown or out-of-namespace UUID returns HTTP 404. A malformed UUID
returns HTTP 400.

Authenticated Users can read the sandbox template catalogue in the same namespace. `GET /api/sandbox-templates` lists retained template identities and readiness.

See [OpenAPI](../api/openapi.yaml) for the summary and profile fields.
Profiles describe current catalogue information. The provider configuration
can change after an Agent becomes archived.

Declared names remain available when the related resource is missing.
`configuration_available` indicates whether the Agent configuration is available.
An all-tools binding includes future advertisements, even if discovery reports
no tools at present. Network policy headers contain names only. Briquettes keeps
raw provider diagnostics, internal resource references, and revision IDs private.
The profile reports whether Briquettes observed a previous prepared revision.
Declared tools and model configuration do not establish actual session access
or connectivity.
