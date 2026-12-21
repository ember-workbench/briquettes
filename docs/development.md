# Development

Use the Go version declared in [go.mod](../go.mod). Run
[scripts/ci-go.sh](../scripts/ci-go.sh) for local verification.
The chart tests run as part of `go test ./...`. They use Helm on `PATH` or
the optional `HELM_BIN` override and run the chart preparation script with
Bash. Missing tools fail the tests. Unit tests run without external infrastructure, credentials, or model calls.

Application/provider errors retain their causes until the HTTP or MCP boundary,
which owns unexpected-failure logging and public error translation. Expected
validation, missing-resource, and cancellation errors do not emit error records.
SSE owns failures after streaming starts: subscription failures emit a generic
stream event and retain diagnostics in logs; write failures stop the stream.

New pushes to an open pull request cancel older queued or running CI runs for
that pull request. Each push to `main` runs independently, including release
publication.

CI uses a lightweight change check for pull requests and pushes to `main`.
When every changed path is under `.scratch/` or `docs/`, or is the root
`README.md`, `AGENTS.md`, or `.gitignore`, it skips the Go/chart and frontend
checks, builds, release tagging, and image/chart publication. Any change outside
those paths runs the normal
pipeline, including runtime prompts and skills written in Markdown. Pull requests
compare the entire PR against its merge base, so a later documentation-only
commit does not hide earlier code changes. Pushes compare against the previous
revision. Initial pushes without a previous revision run the normal pipeline.

## Test boundaries

Use unit tests for work-item rules and transport tests with substituted dependencies.
The standard verification command includes the PostgreSQL suite.

```sh
scripts/ci-go.sh
```

CI runs this command once for the whole module, including the chart tests,
with vet and race detection. Helm lint runs separately. Pure rules and service
decisions use package-local tests. Tagged repository tests live beside their
SQL implementation. Cross-layer tests live in `tests/integration`.

CI uses Testcontainers with PostgreSQL 17. Each test package shares its container,
and each persistence test creates and drops an isolated database. On workers
without Docker, supply a PostgreSQL test service via `BRIQUETTES_TEST_POSTGRES_URL`.
Its role needs permission to create databases. The same tests run with either
backend. An unavailable database fails verification.
The suite runs River workers against that database, using local kagent and
sandbox fixtures. It covers conversation ownership, cross-replica creation,
worker restarts, early and repeated callbacks, a lost dispatch write, cancellation
and sandbox cleanup. It does not require cluster credentials or live models.

### Catalogue controller

Default tests use the controller-runtime fake client for resource mapping,
malformed references and cache failures. CI also runs the manager against
a local envtest API server and etcd with the [versioned kagent CRDs](../tests/integration/testdata/kagent-crds/README.md)
to verify the observations delivered by namespace and label watches. A separate
PostgreSQL test verifies that offline deletions and newly watched Agents reach
the assignment query. Run both controller tests with

```sh
go test -race -count=1 -tags=integration ./tests/integration -run TestCatalogueController
```

Envtest caches pinned binaries on the first run or uses a directory
provided through `KUBEBUILDER_ASSETS`.
It never uses the current cluster. It exercises Lease acquisition, offline
deletion, retry and watch delivery. It does not verify deployed permissions
or multi-pod failover.

## Generated REST contract

Edit the [OpenAPI contract](../api/openapi.yaml) first, then run `go generate
./api`. Commit the contract and generated output together; do not edit generated
code. The [generation directive](../api/generate.go) owns the generator pin.

## Build and release configuration

The [CI workflow](../.github/workflows/ci.yml) owns verification, release
tagging, and matching image/chart publication. The [Dockerfile](../Dockerfile)
owns the container build. With the workflow's pinned Helm version installed,
run `scripts/ci-helm.sh` to check chart rendering and packaging locally. Skill selection is
folder-driven: add canonical skill files and relative links under
`skills/agents/<role>/`, following the [skills guide](../skills/README.md).
Chart checks prepare the derived binding index automatically and verify selection
changes, payload exclusion, and Helm's encoded release-record size. See the
skills guide for direct local Helm commands.

## Prompts and schemas

Standing instructions live in [the chart’s prompt files](../charts/briquettes/files/agents/).
Edit them directly; chart checks exercise their rendering and packaging. Tool descriptions and schemas own operation instructions and argument
documentation; role prompts own responsibilities and coordination policy. Edit
usage documentation in the MCP definitions rather than copying it into prompts
or guides. Experts can investigate and work in the prepared shared sandbox using
their assigned tools; see the [tool contract](workflow-contract.md).

Authored [tool-input schemas](../internal/mcpserver/schemas/) are separate JSON
files embedded by the MCP package. Structured tool-output schemas and REST contracts
remain generated; the sandbox file/command tools return text content. Expert answers are free-form and do not require a task-result
schema.

See [architecture](how-it-works.md) for responsibility boundaries and [workflow
contracts](workflow-contract.md) for the expected agent results.

## Shared sandbox verification

The integration suite composes native MCP, application services,
River workers, PostgreSQL and local
kagent protocol fixtures. It checks preparation acceptance, frozen bindings,
shared file access across expert sessions, first-message tool routing, local-style file/search/edit/shell execution, uncertain-start handling, notification outcomes and
completed-item rejection. It makes no model calls, cluster requests or GitHub
writes. The local protocol fixture uses the actual upstream guest filesystem and
process services against temporary confined directories and real child commands;
Git cloning remains substituted. It does not
establish remote image compatibility or successful Git publication.

After separately authorized homelab preparation/deployment, use a fresh foreman
conversation and the configured demo repository for a manual acceptance run:

1. Ask for a small Markdown contribution, allowing a specification if useful.
2. Confirm the work item exists before a sandbox is requested; discussion alone
   must not allocate one. Confirm the request returns while preparation runs.
3. Verify the release-matching guest/tools image starts with writable runtime
   directories, configured Git author identity and credential-free Git-proxy
   clone access. Check the foreman receives a sandbox readiness message.
4. Let the foreman choose experts and direct authoring/review in the shared
   sandbox. Confirm their distinct sessions see the same document without IDs
   in tool arguments. Inspect the actual diff and reported verification.
5. Push a new semantic branch through the configured proxy, report its name and
   commit, and confirm it exists remotely. Do not create a PR or merge.
6. Check native expiration using the configured lifetime; do not infer cleanup
   or process recovery from the unit suite. Any cluster check requires the
   homelab repository's explicit permission, including read-only inspection.

The shared gateway origin intentionally permits more than Git paths initially.
Dedicated Git-only routing, JWT hardening, and exclusive writer control remain
separate increments.

The default suite verifies file semantics, Unicode and quoting, output bounds,
command continuation, output pagination, explicit cancellation and ordinary
child cleanup, MCP contracts and gRPC routing without model calls. Observation
cancellation leaves commands running; the test owns explicit cleanup.

### Codex harness timeout boundary

Codex can consume these tools through kagent's existing MCP binding. It does not
replace its built-in local tools: role instructions and tool descriptions must
continue to direct repository work to the shared sandbox.

Codex documents a default 60-second MCP tool timeout (`tool_timeout_sec`), but
the pinned kagent Codex adapter does not render that field and ignores
RemoteMCPServer timeout overrides. Shell start/read operations therefore wait at
most 30 seconds for completion before returning a handle. File/API setup and
observation share a request budget below the MCP deadline. The command itself
continues independently under the existing guest one-hour watchdog; Briquettes adds
no execution deadline. No custom guest or harness image is needed for this trial.

The local guest fixture verifies surviving interrupted reads, handle routing,
reconnection through another client, output continuation, and explicit cleanup.
These checks make no model calls and do not establish a live Codex/harness
acceptance run. Deploy matching tool allowlists and use fresh conversations.

References: [Codex MCP configuration](https://developers.openai.com/codex/mcp/);
pinned kagent `harness/codex/internal/adapter/adapter.go` and
`core/internal/translator/codex/mcp.go` at a08cde76ad64.


## Web workspace verification

Conversation input limits count decoded UTF-8 bytes. Message submissions have a
separate encoded JSON body budget: six times the one-MiB text limit plus 64 KiB
for framing, identifiers, and optional answers. Answers and whitespace share that
bounded budget; other REST bodies retain their one-MiB cap.

Use Node.js 24.23.0 (the CI/container version) or a supported newer runtime:

```sh
npm --prefix web ci
npm --prefix web run generate
npm --prefix web run typecheck
npx --prefix web playwright install --with-deps chromium
npm --prefix web run build
npm --prefix web test
```

`generate` runs pinned `openapi-typescript` and `@hey-api/openapi-ts` generators
against the same OpenAPI contract as `go generate ./api`. Commit
`web/app/api/schema.ts`, `web/app/api/generated`, and the Go outputs with contract
edits; CI checks reproducibility. `typecheck` uses `ember-tsc` to check TypeScript
and `.gts` templates. Build before testing: the browser suite starts the production
Go static handler against `web/dist`, intercepts only API fixture requests, and
checks emitted assets/cache rules and unbuffered POST SSE through the Vite proxy.

The web Prettier config loads the Ember template-tag plugin. From `web/`, run
`npx prettier --check 'app/**/*.gts'` to check template formatting.

The workspace uses Real Enums for statuses and transcript entries. Enum members
supply badge and speaker labels, icons, and the checks for running and waiting
tasks. API payloads, query data, and stored delivery records use strings. Convert
those strings at the call site that needs an enum member. Agent appearance uses
optional presets keyed by the agent name from the work item.

Millwork parses RFC 3339 timestamps at runtime for transcript ordering and
display. Briquettes keeps the original strings in task views and reads their
millisecond values where the workspace needs to sort or format them.

Unit tests live beside framework-independent modules such as the A2A task
projection and the work-item team list. Vitest discovers `app/**/*.test.ts`. Embroider's
`staticAppPaths: ['api', 'components']` keeps explicitly imported API/components
and colocated tests/harnesses out of the automatic application registry.
`npm --prefix web run test:unit` runs the unit tests without a browser.
`npm --prefix web run test:ember` first runs the Node startup/readiness regressions,
then starts a finite Vite/Ember test server and runs
colocated `*.rendering-test.gts` tests through QUnit and `ember-qunit` in real
Chromium at desktop and phone widths. It uses Harnessed core/Ember 0.11 for
workspace controls, Joinery 2.3 harnesses for list search, dialogs, buttons,
choices and transcript scrolling, and Formwright 4.4 form harnesses. The app
pins Harnessed directly to a version that both test-support packages accept.
The dedicated test page imports tests explicitly, creates an application with
`autoboot: false`, and uses Ember's renderer and settled interaction helpers.
The briquettes assembles complete stdout lines and strips terminal styling before
reading Vite's listening address, so CI color codes and split pipe writes do not
hide readiness. Startup/build output remains visible; failures report a bounded
stdout tail, exit status or the unchanged 120-second startup deadline. Initial
test-page navigation uses the same budget because dependency optimization may
continue after Vite reports its listening address. The proxy
POST SSE smoke uses the same readiness helper and an ephemeral port; both Vite
children have bounded TERM/KILL cleanup. Dialog journeys wait for actual opener
focus after dismissal: Joinery restores focus in a later task, so dialog removal
alone is not a settled-focus signal.
The separate production Go release journeys remain in `test:browser`.
`npm test` runs unit, Ember rendering, then Go release browser tests. Use
`BROWSER_TEST='name pattern' npm --prefix web run test:browser` to isolate a journey.
Frontend tests substitute network I/O and cover expert navigation,
read-only expert transcripts, immediate ordinary sends, inline rejection and
uncertain-delivery recovery, first-message creation/navigation, identity
reconciliation across omitted transcript content, newer-draft ownership across
creation and leaving/reopening a conversation, repeated Edit attempts after a
newer draft blocks restoration and after another rejection without remounting the
composer, consumed recovery across remounts, destination-draft conflicts, stream
reconciliation/reconnection, work-lane navigation, cancellation confirmation, and
structural accessibility through axe. The browser suite checks Chromium at desktop
and phone viewport sizes, including both sides of the 1,050 px and 760 px pane
transitions and a reduced phone viewport. These checks do not establish visual
contrast, screen-reader behavior, iOS Safari, or a real mobile virtual keyboard.

To reproduce the Ember screenshot matrix after building:

```sh
node web/tests/capture-release.mjs
```

This starts the Go release host, writes the captures and their manifest under
`web/test-results/parity/after-ember/`, and shuts down its server and browser.
The optional `PLAYWRIGHT_MODULE` and `CHROMIUM_MODULE` environment variables
support a separately installed browser runtime on minimal sandboxes. Ordinary
CI uses Playwright's installed Chromium.

The Go integration journey composes production HTTP handlers, conversation
services, official local A2A/session protocol fixtures, native MCP, and the
PostgreSQL test database. It exercises creation/discovery, message history,
recorded expert linkage, foreman-only control, explicit same-task continuation, and durable cancellation intent/cleanup. Separate protocol/transport tests check native subscriptions and
release of subscriptions after HTTP disconnect. No live model calls are made.

For manual acceptance, run the frontend against a separately authorized deployed
Briquettes and verify desktop/narrow layouts, keyboard focus and drawer return,
long code/table overflow, conversation start/send, expert inspection, input-required
continuation, stream recovery, and cancellation followed by retained state. Do not
confuse fixture checks with deployed model/provider acceptance.

The local regression suite also covers ascending provider pages with more than
one window, large message excerpts, pending messages outside the window, typed
native question correlation, interleaved message/artifact timelines, dialog focus
return, context dismissal on navigation, cancellation intent after revisiting a
view, and idle HTTP/2 heartbeats. A standard A2A client fixture verifies subscription payloads and release after
HTTP disconnect. No browser rendering or live-service
acceptance is implied by those checks.

Agent directory and profile verification uses the same production release host
and REST fixture boundary. After building, `node web/tests/agent-profiles.mjs`
checks desktop/mobile Workspace navigation, search and archival filters, stable
UUID links, profile disclosures, independent readiness/grant feedback and page
states. It writes labelled directory, profile, archived/failed-update, expanded
instructions, capabilities and network captures at 1440, 768 and 390 px under
`web/test-results/agent-profiles/`, with a manifest. This journey also runs in
`test:browser`. Colocated Ember tests exercise Joinery input, toggle-group and
disclosure harnesses and sanitized Markdown. Work items and Agents use Joinery
Page, ToggleGroup, InputGroup, Card and Badge with a common Workspace page frame,
responsive card grid and theme. The browser journey verifies heading and card
alignment, status badge styling and typography at 1920,
1440, 768 and 390 px. After building, `node web/tests/agent-visuals.mjs`
captures the unchanged selected Profile B reference and running app with matching
prototype content at 1440, 768 and 390 px. It writes full-page comparisons and
computed layout measurements under `.scratch/agent-profiles/evidence/visual-follow-up/`.
Inspect the rendered comparisons; passing behavior tests and saved screenshots
alone do not establish visual fidelity. Catalogue query integration tests
live in `internal/agents/postgres/profiles_integration_test.go` and require the
normal PostgreSQL test service; fixture browser tests do not establish database
or provider integration.
