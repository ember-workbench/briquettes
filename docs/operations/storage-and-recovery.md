# Storage and recovery

Temporal stores work-item state, queued expert requests, and their accepted
provider references. Kagent stores expert execution state, answers, and
conversation history. Temporal is Briquettes's only application store.

## Accepted work and restart

Accepted provider references survive a worker restart. If an MCP send
acknowledgment is lost, check the expert's requests on the work item and reuse
the recorded response ID. A confirmed busy rejection can be retried with the
same message ID. An unconfirmed send may have started work, and retrieving an
answer requires an accepted provider reference.

If a notice is delayed or unavailable, use the expert's read tool with the
original response ID. Closing a work item stops pending dispatch and notice
delivery.

## Retention and completion

REST reads query current or retained completed/canceled workflow state. Collection
visibility is eventually consistent; exact get is the read-after-create path.
Temporal namespace retention is unchanged. Once workflow histories expire, there
is no independent work-item projection to recover. Kagent's retention separately
determines how long referenced conversation histories and answers remain
readable. Event archival and retention management are deferred.

MCP detail reads and completion derive their target from the caller's conversation
and validate the recorded owner. Listing and REST detail reads remain available
across retained items. Completion retries validate ownership before returning
retained state, including when workflow closure races the request.

Expert completion never completes a work item. The foreman's explicit completion
command records summary/caller and closes the workflow after accepted handlers
finish. Equal retries return retained state; different summaries conflict. The
foreman conversation remains available in kagent. One conversation owns one
item; new tracked work uses a new foreman conversation and item.

Shutdown cancels request waits, drains HTTP, stops the worker, and closes owned
clients. The [opt-in restart smoke](../development.md#test-boundaries) exercises
a real Temporal worker restart with fake agents. In-memory tests do not
establish OS-process restart, model behavior, or deployment compatibility.

Compose persists development Temporal data in its `temporal-data` volume.
Production persistence and backups belong to the Temporal deployment. Existing
application database declarations remain untouched. Superseded workflows and
tool contracts have no compatibility or migration scaffolding; use fresh
conversations and development runs for this pivot. Stored histories are not
deleted.

## Sandbox preparation

The item workflow privately freezes the repository's optional sandbox template
binding and retains its stable creation request, provider sandbox reference,
clone process reference and outcome-notification references. The public item
exposes only preparation status, expiration and bounded failure. An accepted
request survives cancellation of its HTTP/MCP wait. Repeated requests return
that same state and never automatically replace failed preparation.

Lifecycle creation retries use identical inputs and request identity. Starting
the clone has one activity attempt: a lost start response or activity completion
records uncertainty instead of starting another clone. Once its process reference
is recorded, output observation can reconnect without starting work. Loss of the recorded clone process, expiry and unsuccessful clone exits fail
preparation. Completed process handles can later be evicted independently of
repository files; a missing handle fails that process operation, without
invalidating the entire sandbox. Temporal replay preserves
recorded progress; it does not make arbitrary external commands exactly-once.

After preparation, Briquettes sends a ready/failed message to the existing foreman
session. Busy and transient delivery errors retry with exponential backoff
from one second up to thirty seconds while the item remains open. Retries use
the same message ID so kagent can deduplicate an uncertain delivery. Permanent
rejections are retained/logged separately; sandbox readiness remains available
on the work item.

Completion stops new preparation steps and notification attempts and drains active
bounded activities before workflow closure. It does not delete the sandbox.
Briquettes requests a 24-hour lifetime when creating a sandbox, rather than inheriting
kagent's one-hour default. The installation's maximum TTL must allow 24 hours.
Existing sandboxes retain their recorded expiration. Kagent's native expiration
owns cleanup; activity does not extend lifetime and there are no renewal,
replacement or suspend/resume tools in this increment.
Completed workflows may retain a ready summary after native expiration; expert
tools check live readiness/expiration before guest I/O.

Expert sessions are created and recorded before their first message is dispatched,
so immediate tool calls can resolve their item. Routing scans conversation-role
visibility memos, queries only matching histories, and rechecks recorded membership
before accepting a unique item. Unrelated unreadable histories do not block tools;
visibility lag can still produce transient unavailability. Missing,
ambiguous or completed-item membership never falls back to a shared global sandbox.
This is a prototype lookup, not a scalable index or a verified identity boundary.

## Local-style sandbox tools

The six `br_sandbox_*` interfaces use existing kagent file/process primitives.
There is no executable installation or private request-file transfer. Existing
ready sandboxes can resume tool calls after the corrected Briquettes is deployed;
the public names/arguments and preparation state are unchanged. Files left by
the previous implementation are unused and expire with their sandbox.

Interactive tool calls are not durable Temporal activities. A lost response must
not cause automatic mutation retries. Native file transfers enforce the guest's
workspace root. Reads are streamed into bounded file pages; exact edits are
bounded and validated before writing, though concurrent edits remain coordinated
by the foreman. Interrupted writes may be partial.

Commands use the guest's installed Bash/`ls`/`grep` through the process API.
The native watchdog enforces the requested timeout. On cancellation or a broken
output stream Briquettes signals the recorded process group and waits for exit,
using a separate bounded cleanup context and a kill fallback. On ordinary return
the per-command Bash template requests TERM cleanup in the same process group;
it does not create a second execution environment. Detached or signal-ignoring
children are not guaranteed to be cleaned up on normal return.
Completion notifications apply to sandbox preparation and expert requests,
not individual bash calls.

## Workflow cancellation

Use Temporal **Cancel** on the work-item workflow to cancel coordination and mark
the retained work item `canceled`. Briquettes lets in-flight sends settle, then lists
and cancels active tasks in every retained foreman and expert session. Session
references and cancellation activity progress survive worker restarts. Existing
conversation history is preserved; completed tasks are skipped.

Cleanup is bounded: dispatch draining takes at most two minutes, followed by
concurrent session cleanup with at most three attempts per session within one
minute (30 seconds per attempt). Failed session/task cancellation is recorded in
activity history and logs with work-item and session identity. Task failures also
include task identity. Check these failures if agent execution continues after
the workflow closes. Provider availability and external messages arriving after
the sweep can prevent all execution from stopping. **Terminate** closes a workflow
without running cancellation cleanup. Normal work-item completion is unchanged.


## Operator workspace recovery

The web API adds no transcript database or process-local conversation registry.
Provider session discovery restores foreman conversations after Briquettes restarts;
retained work-item records restore expert relationships. Each system’s retention
still applies independently. An expired work item can make its expert scope
unavailable even when the provider retains the session.

The browser stores composer drafts locally by conversation ID. Drafts remain on
that browser/device; no draft synchronization is provided. An accepted send clears
its draft. Failed or uncertain sends retain it and instruct the operator to check
canonical history before another submission. Live reconnects re-read state and
re-subscribe rather than repeating messages.

`POST /api/work-items/{id}/cancel` durably updates the owning workflow with
`cancellation_requested` before acknowledging. The workflow itself drives the
existing cleanup/cancellation result; browser/API-process loss cannot discard that
intent. Every client reads the same flag. Acknowledgment can precede cleanup.
History and conversations are retained, not terminated or deleted.

Conversation-role associations are also published in Temporal visibility memo.
They are routing hints, rechecked against the matched workflow state, and expire
with that workflow. Work-item-scoped links validate membership directly and do not
need the association memo to read older retained items.
