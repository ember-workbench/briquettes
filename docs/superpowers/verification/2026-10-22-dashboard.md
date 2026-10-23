# Basic dashboard verification

Implemented the approved dark dashboard with repository discovery, run selection,
saved/live agent output, public reads and protected writes. Desktop run navigation
and agent output have independent scroll containers. Mobile uses page scrolling
and a bounded output panel. The timeline displays observed steps and repeated
visits, not future configured graph nodes.

## Automated evidence

- Baseline `go test ./...`: passed before product changes (required access to
  the Go build cache outside the sandbox).
- Repository discovery/timestamp test: first failed because the new query/types
  did not exist; passed after implementation against PostgreSQL. Includes distinct
  paging, validation, multiple executions and unauthenticated generated API reads.
- Public route tests: first failed against the old auth policy; passed after
  explicit read classification and OpenAPI security changes. Mutations, internal
  routes and lookalike paths stay protected. GET wire responses validate against
  OpenAPI; HEAD uses the existing GET compatibility handler.
- Asset test: first failed for the missing handler; passed with the explicit
  embedded asset allowlist and expected content types.
- `node --test internal/dashboard/state.test.mjs`: 9 tests passed. Covers exact
  cursors, duplicates, replacement generations, provider-item grouping, event
  retention, stale selection revisions, list sorting/state replacement,
  bottom-position detection, real Codex payload shapes and terminal step icons.
- `go test -p 1 ./...`: passed after implementation.
- `go test -race -p 1 ./internal/... ./pkg/... ./cmd/...`: passed.
- `go vet ./...`: passed.
- `scripts/ci-integration.sh`: passed. Built the images and ran isolated mock
  Temporal/PostgreSQL/workers, API database startup, worker recovery/replacement,
  independent history volumes/SSE and report upload recovery. TestFactoryMockRecovery
  passed in 128.74 seconds. The script removed only its isolated resources.
- Repeated `go generate ./api`: identical generated-file SHA-256
  `1d9da9efe2c371487565bcbed45c1d4c286d46f3276deedcc07564d2e48d937e`.
- JavaScript syntax checks, Go formatting and `git diff --check`: passed.

## Review and corrections

A fresh read-only reviewer identified an item-coalescing bug: reprocessing an
older command-start event could replace newer command-completion output. Added
a failing regression and fixed coalescing to use original source sequence while
retaining publication cursors for resume. Also tested and corrected terminal
progress so completed/failed visits do not keep the active icon.

## Visual review and limitations

Served the actual embedded UI at `http://localhost:8765/dashboard` using a local
sample-event fixture. The user opened it and approved the dark design. This
preview contains sample events; production `/dashboard` uses the real API.

Automated browser inspection was unavailable: no connected Chrome browser was
available and native Chrome access was not approved. Thus reconnect timing,
responsive layout, original-source dialogs, very long lists and scroll anchoring
were reviewed in code and partly covered by state tests, but not independently
verified in an automated browser. No automated screenshot or browser success is
claimed. Claude event capture, raw terminal stdin/stdout streaming and future-step
graph visualization remain outside scope.

## Root URL follow-up

The user approved moving the dashboard to `/` and JSON service information to
`/service-info`. `/dashboard` remains an alias and asset prefix. Tests first
failed against the old routes, then passed after updating OpenAPI, generated
client/server routes, public route classification and the exact root UI mount.
GET and HEAD serve the dashboard directly without redirecting; service JSON
responses validate against the new OpenAPI path. Existing job/read/write tests
still pass, guarding against root-page routing swallowing API routes.

`go test -p 1 ./...`, race checks for API/dashboard/generated client packages,
all 9 JavaScript tests, formatting and diff checks passed. Regeneration was
reproducible with SHA-256
`03a9b910f092d7df6feccbe7326325a523911e053f1f08e679f181419289a4ff`.
The local sample preview now also mounts the dashboard at the root URL.

## API namespace follow-up

The user requested `/api/*` to separate API resources from web pages. Migrated all
OpenAPI REST paths, SSE, worker publication/uploads, A2A transport/discovery URL,
CLI status links, auth matching, upload-limit routing, local Compose probes and
current documentation. Client base URLs remain origins; generated clients supply
the prefix. Standard agent-card discovery stays at its standard path. `/health`
is retained only for compatibility with deployed Kubernetes probes; all other
old unprefixed API paths are removed. Writes remain authenticated.

Updated route/client tests failed before implementation, then passed. Added checks
for old web-path separation and GET/HEAD legacy health availability. Fresh
read-only review found only stale OpenAPI examples; corrected those and
regenerated the embedded contract.

- `go test -p 1 ./...`: passed.
- Race checks for API, capture, publication client, dashboard, generated client and
  submit CLI: passed.
- `go vet ./...` and all 9 JavaScript state/presentation tests: passed.
- `scripts/ci-integration.sh`: passed with namespaced submission/A2A, event and
  artifact publication, history/SSE, API database startup, process replacement and
  report recovery. Mock workflow recovery passed in 129.21 seconds.
- Repeated API generation is identical; final generated-file SHA-256:
  `1b74560856f5d869b190f434c40b40ca8edf3c2af2202fc427359fbbc385dffb`.

This is a route change for external callers. Update/regenerate clients and roll
the API and worker images together. The compatibility health alias avoids
breaking existing probes during that rollout. pull request describes the namespace and
rollout requirement. Browser automation remains unavailable as noted above.

## Agent feed and source inspection follow-up

The feed now shows native Codex messages, reasoning, commands, tools, file changes,
searches, plans and agent errors, plus the captured input prompt. Scheduler events,
worker lifecycle records, context/schema envelopes and saved worker responses are
excluded. Provider item updates still coalesce into one entry. The user approved
the real-data preview and chose to keep one shared feed across agent sessions for
now.

Source inspection renders expandable fields and readable multiline text. Known
base64 byte wrappers are decoded without guessing at arbitrary strings. Binary
Temporal originals use the already decoded provider event for display and retain
an original-byte download; invalid UTF-8 is not rendered as replacement characters.
Oversized prompt/message references retain an Inspect original entry.

- All 17 JavaScript state/presentation tests pass, including source filtering,
  prompt extraction, byte decoding and binary-original handling.
- Replaying 93 real recorded homelab events produces 19 visible entries: two
  prompts, three agent messages, thirteen completed commands and one file change.
  No scheduler events or worker saved responses enter the feed.
- `go test ./internal/dashboard` passes, including the newly embedded output
  module. No REST contracts or backend behavior changed in this follow-up.
- The user previewed the actual UI at `http://localhost:8765/` through a local
  read-only proxy to the public API. Browser automation remains unavailable;
  responsive layout and scrolling have no additional automated browser evidence.
