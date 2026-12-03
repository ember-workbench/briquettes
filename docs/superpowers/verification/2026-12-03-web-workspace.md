# Web workspace verification

Branch: `feat/web-workspace`.

## Delivered behavior

React/Vite workspace served by Briquettes, with responsive navigation/context drawers,
foreman conversation creation and messaging, read-only linked expert conversations,
work-item detail and role swim lanes, actual request/message states, safe Markdown,
local composer drafts, correlated question forms, and confirmed work cancellation.
There is no seeded application activity or separate hosted service.

The public API is conversation/message based. One submitted message maps directly
to an A2A task in the kagent adapter; clients do not negotiate A2A extensions or
select native task IDs for normal replies. This currently preserves the Briquettes
message abstraction, which differed from the user's intended task terminology.
Explicit task APIs, richer working feedback, and chat-level Stop are deferred
follow-up work. Promoting tasks across existing code remains a separate refactor.

Cancellation intent is retained by the workflow and returned on work-item reads.
The workflow drives cleanup after recording intent; a browser/API-process loss
cannot discard an acknowledged cancellation. Existing external Temporal cancellation
continues through the same cleanup logic.

## Automated evidence

- `scripts/ci-go.sh`: Go vet, complete suite, and race suite.
- `scripts/ci-helm.sh`: both chart lint variants and chart tests.
- `npm --prefix web run typecheck`.
- `npm --prefix web test -- --run`: 17 tests across six files.
- `npm --prefix web run build`: production assets and bundled local fonts.
- `go generate ./api` and `npm --prefix web run generate`: checked-in Go and
  TypeScript transport generation; reproducibility checked before handoff.
- `git diff --check`: whitespace validation.

Tests cover official local A2A/session protocol calls, scoped expert membership,
server-selected message continuation, native HITL question correlation and extension
headers, oldest-first provider pagination with a latest-window abstraction, a
pending message outside the current window, large excerpts/single-message reads,
interleaved message/artifact timestamps, stream disconnection and reconnect,
uncertain-send drafts, blocked browser storage, keyboard focus return, context
closure on expert navigation, recorded pre-session requests, and retained
cancellation intent/cleanup.

The HTTP/2 heartbeat regression was reproduced with the old armed write deadline:
the local TLS stream failed after ten seconds. Clearing the deadline after flush
kept the same test connected through the real fifteen-second idle heartbeat.

## Independent review

A fresh reviewer examined the original completed branch. Eight substantive findings
were reproduced and addressed in one fix pass: long-history/current-message discovery,
expert write isolation, unrelated workflow read fan-out, native question replies,
large histories, pending cancellation continuity, dialog focus/context navigation,
and merged transcript chronology. The functional findings labeled minor—HTTP/2 idle
deadlines, pre-session request visibility, and public identifier constraints—were
also addressed. The user then clarified the preserved message abstraction and
server-owned continuation/cancellation responsibilities; dedicated tests cover these.

## Implementation decisions

- Event notifications reconcile bounded canonical reads rather than duplicating
  native artifact delta merging in clients. Cost: bounded additional read traffic.
- TypeScript is pinned to 5.9.3 because the pinned OpenAPI generator requires its
  supported 5.x compiler API. Cost: defer TypeScript 7 until that integration supports it.
- A direct scoped message-read endpoint supports retained references beyond loaded
  windows. Cost: one additional public API operation to maintain.
- The frontend retains at most ten history windows and keeps the current window.
  Cost: older records beyond 300 need a specific message link or paginated API client.
- Work-item-scoped links validate directly; lightweight Temporal memo locates other
  associations and is verified against authoritative state. Cost: unscoped discovery
  can scan visibility metadata; it does not query every workflow history.
- Provider pages are ascending, so cold reads scan metadata into a fixed-size tail;
  subsequent refresh cursors start near that tail. Cost: cold lookup scans metadata
  until the end, under a thirty-second request bound.
- Cancellation intent is a workflow update that triggers existing cleanup, not
  browser-maintained state plus a separate RPC. Cost: matching workflow code is
  required for this evolving prototype.

## Verification limits

Rendered desktop/mobile inspection could not run. Computer Use repeatedly denied
Google Chrome, including after explicit user reauthorization and a fresh tool
session; the Chrome browser integration was also unavailable. Structural axe checks,
DOM interaction tests, source-level responsive styles, and a production build do not
establish measured contrast, screen-reader behavior, virtual-keyboard layout, or
visual polish. These need rendered acceptance.

No live models, deployed kagent/Temporal, cluster operations, image build, publishing,
merge, or push were performed. Protocol fixtures and in-memory workflows establish
local integration behavior, not deployed-service acceptance.

## Composer-first entry follow-up

New conversation opens a full workspace with the composer focused. Opening it does
not create a session; the first send creates it with a title derived from the first
request and then submits that request. The naming modal was removed following user
review of the local mock. Tests cover first-send ordering, no writes on opening,
uncertain creation recovery, and uncertain delivery with a retained draft in the
created conversation. The local mock uses isolated sample data outside the repo;
it is not live-provider or agent-rendered browser acceptance.
