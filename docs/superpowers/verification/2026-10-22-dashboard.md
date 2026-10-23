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
