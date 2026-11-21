# Foreman-owned Work Items and Expert Messaging

This is the single authoritative plan for `feat/conversation-first-intake`.
The user authorized implementation after reviewing the flow below. Earlier intake
and webhook designs are superseded; their history remains in Git. Do not create
another plan, handoff document, or hidden worktree.

**Status:** Implementation, local verification, independent review, commits and
PR synchronization complete. Live validation is deferred until deployment.
Both PRs remain drafts. Nothing is deployed.

## Agreed first cut

1. One internal work item belongs to exactly one foreman conversation. The foreman
   creates it before messaging any expert and explicitly completes it when its
   goal is satisfied. Expert completion never closes the item.
2. Creation automatically records the actor and current conversation from the
   incoming JWT. Inside the adapter, derive the session from the pinned provider's
   `actorName` form `session-<UUID>`. Preserve `actor_id` and `actor_name`; no new
   agent-supplied linking argument or API lookup is needed.
3. Keep the configured repository binding on the work item. Do not automatically
   pass it or the ticket to triage. Experts receive the context the foreman sends.
4. Triage simply responds to the foreman with the requested content. Its identity
   does not describe tickets, issue trackers, item creation, or a fixed JSON
   result. No fake issue ID or issue-attachment tool is needed in this slice.
5. Experts have no work-item discovery/read/mutation tools. The foreman's tools
   are the application boundary that validates business-state changes. Expert
   answers are information, not implicit commands, and may be ordinary text.
6. MCP descriptions/schemas carry tool usage details. Identity files describe
   roles and responsibilities. No skills are added for this first cut.

## Message and response contracts

| Operation | Arguments | Result |
| --- | --- | --- |
| `br_create_work_item` | `title`, `description`, `repository` | `work_item_id` |
| `br_find_work_items` | None | All retained `items` |
| `br_get_work_item` | `work_item_id` | Current/retained ticket state |
| `br_send_triage_message` | `message` | `response_id` |
| `br_get_triage_response` | `response_id` | `status`, available free-form `response` |
| `br_complete_work_item` | `work_item_id`, `summary` | Completed ticket state |

Only the foreman receives these tools. Missing work-item state produces a
validation error before expert dispatch; there is no automatic ticket creation.
Messages reuse one triage session per work item. The accepted session/task IDs
are recorded durably before returning `response_id`. Its value is the native task
ID, named by its domain purpose; do not invent another ID or translation layer.

Retrieval reads the selected task, rather than the latest message in the session.
Statuses are `pending`, `completed`, `failed`, `canceled`, `rejected`, `needs_input`,
and `needs_authentication`. Native input/authentication continuation is outside
this slice. Expert answer JSON Schema validation is not required. Tool inputs and
explicit ticket commands still have validated contracts.

The foreman retrieves answers as tool output. There are no pushed follow-up
messages, webhooks, background pollers, or streamed transcript events in this cut.
Future ready notifications can direct the foreman to the same response-read tool.

## Stored shape and responsibility

The work item retains normal ticket/repository fields, creation attribution,
explicit completion, and these conversation references (abbreviated):

```json
{
  "foreman": {
    "actor_id": "foreman-actor",
    "session_id": "foreman-session"
  },
  "experts": {
    "triage": {
      "session_id": "triage-session",
      "tasks": [
        { "task_id": "triage-task-1" },
        { "task_id": "triage-task-2" }
      ]
    }
  }
}
```

Task entries also retain sending-caller attribution. Tasks stay grouped beneath
that expert's conversation, without a separate flat task history. Kagent owns
status, answers, and transcripts; work-item records contain references rather
than message copies. Temporal's execution history necessarily records dispatch
inputs and returned references. References support exact-response retrieval and
recovery. Kagent retention determines how long its histories remain available.

One session holds each expert's successive tasks. Pinned kagent serializes active
work in a session; different experts can use separate sessions concurrently.
The work-item workflow protects first-session creation against overlapping sends.

## Implementation and verification

- [x] Replace original request/result history with owning-foreman and grouped
  expert-session/task references. Update OpenAPI before generating wire types.
- [x] Derive required caller session in the JWT adapter without adding signature,
  issuer, audience, expiry verification or caller-role authorization.
- [x] Replace intake/callback coordination with an item Update that sends once and
  records accepted references. Reuse the expert session across messages.
- [x] Expose message/response-read tools. Return free-form answers from the selected
  task; defer expert state/answer storage to kagent.
- [x] Update identity files and homelab allowlists together; triage has no tools.
  Preserve Warp notices. Remove obsolete callback configuration.
- [x] Replace superseded tests and guides with the resulting behavior.
- [x] Complete vet, default/race tests, generation/build checks, local manifest
  renders, prompt revision checks, and a fresh-context read-only review.
- [x] Commit and push the changes to the existing feature branches/draft PRs.

Evidence so far: session-extraction regression observed RED without the stored
session and GREEN after extraction; dispatch regression observed RED from the
mandatory empty push config and GREEN without callback registration. New
workflow tests initially failed on missing ownership/message contracts. The SDK
Update test then exposed missing activity timeouts on the update's own context;
propagating the options fixed it. The complete default suite currently passes. Vet/race checks and build pass,
REST generation is reproducible, and both application/kagent local renders pass.
Prompt source/copy/render equality and the foreman-only tool allowlist are checked.
Application CI is green. Homelab CI exposed a missing standalone WorkerPool schema;
adding that exact kind to the existing CRD exception list gives a local full-tree
Flux Schema result of 737 valid, 0 invalid, 174 skipped resources.

Implementation choices within the agreed scope:

- Item IDs derive from the owning session, giving 1:1 lookup without another
  durable session-to-item index. Equal creation retries return the same item and
  conflicting fields fail. New tracked work uses a fresh foreman conversation.
- Response reads use request-scoped kagent I/O, without storing expert answers in
  Temporal activities or mirroring status. The work-item workflow owns dispatch
  and references; kagent owns the retrievable answer.
- The dispatch activity has one attempt. An uncertain external acceptance remains
  an explicit failure, not a claimed exactly-once guarantee or a blind resend.

## Final review

The read-only reviewer found one Important issue: response retrieval used the
current configured expert target while sends used the work item's retained
binding. The integration regression changed deployment configuration after
creation and failed with task-not-found before the fix. Retrieval now reads the
same private retained binding; the regression and complete vet/default/race suite
pass. No Critical or Minor findings were reported.

A separate adapter regression established that response reads request only one
history message for the selected task. Final-answer extraction also supports an
answer stored in that task's history. Both regressions were observed RED then
GREEN. The foreman receives normalized status/answer, not the full task detail.

The review set aside explicitly deferred JWT/role hardening, workflow replay
compatibility, exactly-once recovery of uncertain external sends, native
input/authentication continuation, live service/model checks, and deployment image
compatibility. These remain the documented boundaries, not implemented features.

## Standing constraints

Treat this as a prototype. Replace superseded behavior directly, including tool
contracts, prompts, workflow replay and configuration; no compatibility adapters.
Use named constants, GoDoc, idiomatic import grouping/gofmt, file-based prompts
and authored JSON Schemas, and generated REST contracts. Keep provider mechanics
at adapter boundaries. Prefer Temporal SDK in-memory/virtual-time tests. Default
checks require no Docker, model calls, cluster, or external service.

No database changes, retention management, event bus, JWT hardening, issue tracker,
PR/approval lifecycle, or general ticket-update API is in scope. No cluster or
secret-store access is authorized. Direct kagent UI conversations remain owned by
kagent; MCP operations bind references without intercepting arbitrary chats.

Both normal checkouts use `feat/conversation-first-intake`:

- Application: `/Users/example/Development/briquettes`, draft PR
  previous pull request.
- Homelab: `/Users/example/Development/homelab`, draft PR
  previous pull request.

Keep homelab's `apps/base/briquettes/kagent/` layout, `midnight.dergito.com`,
shared models, current harnesses/models, pool names/counts, preserved database and
reconciliation entry, namespace and Temporal registration. Prompt copies must
match their pinned application revision. The deployment image must support this
contract before homelab is merged/deployed.

The real-Temporal restart smoke is opt-in and remains unrun without an installed
Temporal CLI or explicit dedicated test service. Default integration coverage
uses real MCP/A2A transport with the SDK's in-memory workflow environment and
checks reconnect/routing; it does not establish an OS-process restart or live
model behavior.
