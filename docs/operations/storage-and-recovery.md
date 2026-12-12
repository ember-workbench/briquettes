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
command records summary/caller and can acknowledge before sandbox deletion.
The workflow closes after accepted handlers and sandbox cleanup finish. Equal
retries return retained state; different summaries conflict. The foreman conversation remains available in kagent. One conversation owns one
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

Completion and cancellation stop new preparation steps and notification attempts.
Each active bounded activity settles in a disconnected scope before deletion,
including a creation response arriving after closure starts. No subsequent clone
or creation retry starts during cleanup. The workflow then deletes any recorded
sandbox, including a known instance left by failed preparation.

Deletion is a cancellation-independent activity with thirty-second attempts and
one two-minute schedule-to-close budget including retries. The recorded schedule
and final outcome survive worker restarts without resetting that budget. Transient
failures and active-operation conflicts retry; only confirmed deletion or absence
records deleted. Expired instances require the same confirmation. Permanent failure
or budget exhaustion records sandbox status error and relies on existing expiration.
Unknown identity also records sandbox status error without repeating creation for recovery.

REST/MCP retained item details expose optional `sandbox` with one `status`:
preparing/prepared/deleting/deleted/error, optional expiration, and a public
`error` explanation bounded to 4,096 UTF-8 bytes. Provider references remain private.
Cleanup failure cannot alter completed/canceled status or erase the completion summary.
Items without a sandbox request have no sandbox summary. Expert completion alone
does not delete the shared environment. Work-item records and conversation history
remain available after deletion. Previously closed workflows are not reopened for
cleanup; no orphan sweeper or additional background service is introduced.

Briquettes requests a 24-hour lifetime when creating a sandbox, rather than inheriting
kagent's one-hour default. The installation's maximum TTL must allow 24 hours.
Existing sandboxes retain their recorded expiration. Kagent's native expiration
remains the fallback when closure cleanup is unconfirmed; activity does not extend
lifetime and there are no renewal, replacement or suspend/resume tools in this
increment.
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

The sandbox file/command tools use existing kagent process/file primitives.
Interactive calls are not durable Temporal activities. A lost start response may
leave a running command; never automatically repeat that start.

Shell calls wait briefly, then return a handle. Returned handles can be observed
or cancelled through any Briquettes replica. Briquettes keeps no command index or
receipt files: preserve the returned handles. A lost start response may leave a
command running without a recoverable handle; report that uncertainty rather
than automatically repeating the command. Native status/output remain in the
guest's registry and spool. A guest restart loses process state, and retention
can prune completed processes. These appear as `unknown`, not success.

Cancelling an observation or losing Briquettes does not terminate the command.
Explicit cancellation requests TERM and then KILL if needed and attempts to
confirm exit. The Bash wrapper requests TERM cleanup of ordinary background
children when the shell exits; detached jobs are not guaranteed cleanup.
Briquettes adds no command execution deadline. The pinned guest's existing one-hour
process watchdog and native output/concurrency/retention limits remain in force.
Sandbox expiration or suspension can interrupt commands sooner.

Experts retain command handles and finish or cancel their own commands before
handoff. Work-item completion/cancellation deletes the entire sandbox through the
lifecycle above. Provider deletion removes files and terminates remaining sandbox
processes, potentially interrupting operations accepted before closure. There is
no separate guest-command drain; new access to closed items is rejected. If
deletion is unconfirmed, existing expiration remains the fallback. Individual
commands do not send completion notifications.

File transfers remain confined by the guest root. Reads and edits remain bounded;
concurrent edits are coordinated by the foreman and interrupted writes may be
partial. Listing/search use synchronous utilities with their existing cleanup.

## Workflow cancellation

Use Temporal **Cancel** on the work-item workflow to cancel coordination and mark
the retained work item `canceled`. Briquettes lets in-flight sends settle, then lists
and cancels active tasks in every retained foreman and expert session. Session
references and cancellation activity progress survive worker restarts. Existing
conversation history is preserved; completed tasks are skipped.

Conversation cleanup is bounded: dispatch draining takes at most two minutes,
followed by concurrent session cleanup with at most three attempts per session within one
minute (30 seconds per attempt). Failed session/task cancellation is recorded in
activity history and logs with work-item and session identity. Task failures also
include task identity. Check these failures if agent execution continues after
the workflow closes. Provider availability and external messages arriving after
the sweep can prevent all execution from stopping. **Terminate** closes a workflow
without running cancellation or sandbox cleanup. Normal completion also performs
sandbox deletion, independently of conversation cancellation.


## Operator workspace recovery

The web API adds no transcript database or process-local conversation registry.
Provider session discovery restores foreman conversations after Briquettes restarts;
retained work-item records restore expert relationships. Each system’s retention
still applies independently. An expired work item can make its expert scope
unavailable even when the provider retains the session.

The browser stores composer drafts locally by conversation ID. Drafts remain on
that browser/device; no draft synchronization is provided. Ordinary Send clears
the composer immediately and retains a separate local recovery copy in the
transcript, including while the first conversation is being created. You can
write a newer draft while awaiting acceptance; recovery never overwrites it.
When first-session creation succeeds, that newer draft moves to the created
conversation before navigation, and the matching source copy is cleared. A
different destination draft is preserved; the untransferred source remains
available in New conversation. Browser storage failures retain the existing
best-effort navigation fallback.

Edit message restores text only while that delivery is still definitely Not sent.
Applying an edit consumes the recovery action; a later composer remount cannot
restore that old text after a successful retry or after the operator clears it.
Canonical acceptance also prevents a pending recovery action from restoring text.

The transcript uses the same status divider for submission and agent execution:

- **Sending…**: creation or submission is in flight. One ordinary send is allowed
  at a time; agent-busy and incomplete-history restrictions still apply.
- Once the provider accepts the message, or its exact request entry is found in
  canonical history, the divider shows the reported execution state: **Queued**,
  **Working**, **Completed**, or another outcome. Acceptance does not imply
  completion, and no separate Sent receipt remains beneath the message.
- **Not sent**: a definite rejection, with an explanation below the divider, Edit message, and
  Retry send. Editing/retrying keeps that request's identity. A creation failure
  also shows Not sent because no message submission was attempted; Retry send
  checks the same creation request before submitting.
- **Delivery unconfirmed**: a transport, server, or malformed-response failure
  leaves acceptance unknown. Check again reads current conversation history.
  Neither it nor live reconnects automatically resend the message.

Reconciliation uses the submitted message ID as the user-entry ID, separately
from the returned encompassing task ID. Equal text never proves identity.
Acknowledgments without text and refreshes that omit a task cannot erase the local
copy. Missing provider entry IDs and bounded history can prevent exact
reconciliation indefinitely: absence is not evidence of failure, and there is no
message-ID lookup endpoint.

Unreconciled recovery records use browser session storage on a best-effort basis.
Reloaded in-flight records become unconfirmed, never automatic retries. If a
reload interrupted first-session creation before its ID was saved, Check again
opens the conversation list for inspection. Drafts and recovery are not guaranteed
across reloads, storage denial/quota limits, or device changes. Structured question
forms retain their existing submission behavior.

`POST /api/work-items/{id}/cancel` durably updates the owning workflow with
`cancellation_requested` before acknowledging. The workflow itself drives the
existing cleanup/cancellation result; browser/API-process loss cannot discard that
intent. Every client reads the same flag. Acknowledgment can precede cleanup.
History and conversations are retained, not terminated or deleted.

Conversation-role associations are also published in Temporal visibility memo.
They are routing hints, rechecked against the matched workflow state, and expire
with that workflow. Work-item-scoped links validate membership directly and do not
need the association memo to read older retained items.

## Worker pool reconfiguration

The chart's named pools replace the former single `<release>-pool` resource.
Publish the matching chart before migrating consumer values. During a coordinated
maintenance window, finish or stop existing work and scale the old pool down
before removing it. Prepared agent sessions and existing standalone sandboxes can
retain their original pool reference; changing a Harness or SandboxTemplate does
not move them automatically. Start fresh sessions and sandboxes for the new
bindings, then verify the generated worker Pods and Substrate's reported capacity.
Do not treat a successful Helm render as evidence that old work has moved safely.

Worker Pod requests govern Kubernetes scheduling. Its limits establish shared
actor admission capacity, whereas external kagent runtime/sandbox settings size
each actor. Keep runtime overhead inside the worker budget. With gVisor, durable
workspace contents and temporary files consume the actor's memory together with
processes; `/tmp` is capped at half its memory limit without reserving that half
in advance. Larger worker limits alone do not enlarge individual sandboxes.

Native WorkerPool node affinity constrains eligibility but does not guarantee
one worker per node. Check placement and resource pressure after rollout. For
maintenance, scale every chart-owned pool down; do not scale unrelated kagent
pools except through their own maintenance procedure.

### Agent resource reconfiguration

The chart's native resource maps replace role-specific model, tool and compaction
values. Review the rendered resource references before upgrading. The default
spec/implement/review Agents now share `<release>-codex`; Briquettes MCP is registered
as `<release>-briquettes`; infrastructure MCP registrations become `<release>-kubernetes`
and `<release>-grafana`. Finish or stop active work before retiring old resources,
and start fresh conversations to use the new Harness/template/model/tool bindings.
Existing sessions retain their prepared revisions. Changing GitHub MCP access does
not change sandbox Git credentials under `git.githubCredentials`.

## Task API rollout

Briquettes-owned expert task IDs retain their existing values and asynchronous dispatch
semantics; provider task/context references remain private workflow state. The
public expert field is now `task_id`, and work-item expert records expose `tasks`.
Operator APIs use standard tasks instead of naming executions messages.

This prototype replaces the public contract directly. Finish or stop existing
work before deployment: historical workflow inputs and activity payloads can retain
old field names, so retaining identifier values alone does not establish replay
compatibility. If a reset is needed, clear work-item state during the authorized
deployment window, after accounting for active work and owned sandboxes. Development
and verification do not reset data or mutate deployed infrastructure.
