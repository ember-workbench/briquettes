# Storage and recovery

Temporal stores Briquettes's work-item state: ticket fields, frozen
repository binding, frozen expert targets, owning foreman, expert session/task
references, caller attribution, and explicit completion. One work-item workflow
owns this state. Kagent stores task statuses, answers, and conversation
histories; Briquettes has no separate application database or transcript
archive.

Triage, researcher, spec, implement, and review each have one session entry with
its accepted task references grouped underneath it. References are recorded
before the message tool returns. The foreman's `response_id` uses the
corresponding native task ID, allowing a later read to find the exact answer
even after subsequent messages in the same session.

## Accepted work and restart

API replicas share the workflow task queue. A workflow Update executes a short
send activity and records accepted session/task references. Recorded activity
results are reused on replay, so completed recorded sends are not repeated by
worker restart. The continuing session reference is rebuilt with the item state.
A workflow mutex prevents overlapping updates from creating parallel first
sessions or closing the item before an accepted message update finishes.

Canceling an HTTP/MCP wait does not undo an already accepted dispatch. Dispatch
attempts remain one. A send can succeed while its response/activity completion
is lost; Briquettes reports that uncertainty rather than blindly resending.
This does not promise exactly-once external execution. If the tool response is
lost after references are retained, read the item's expert references before
sending again; the recorded task ID is the response handle.

Response retrieval reads the selected expert through its frozen binding directly
from kagent and does not persist answers in the work-item record. It works after
an API restart, and while a completed work-item workflow is retained, using the
same recorded references. No webhook, background poller, or automated foreman
continuation is required.

## Retention and completion

REST reads query current or retained completed workflow state. Collection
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
session. Only explicit proof of nonacceptance permits a retry. Ambiguous delivery
is retained/logged without automatically starting another foreman turn. The
sandbox can remain ready even if notification failed; read the work item to
recover the preparation outcome.

Completion stops new preparation steps and notification attempts and drains active
bounded activities before workflow closure. It does not delete the sandbox.
Kagent's native expiration owns cleanup; activity does not extend lifetime and
there are no renewal, replacement or suspend/resume tools in this increment.
Completed workflows may retain a ready summary after native expiration; expert
tools check live readiness/expiration before guest I/O.

Expert sessions are created and recorded before their first message is dispatched,
so immediate tool calls can resolve their item. Routing scans retained items using
existing discovery; visibility lag can produce transient unavailability. Missing,
ambiguous or completed-item membership never falls back to a shared global sandbox.
This is a prototype lookup, not a scalable index or a verified identity boundary.
