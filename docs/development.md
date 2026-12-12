# Development

Use the Go version declared in [go.mod](../go.mod). Run
[scripts/ci-go.sh](../scripts/ci-go.sh) for local verification. Default tests
should stay cheap and require no external infrastructure, credentials, or model
calls.

Application/provider errors retain their causes until the HTTP or MCP boundary,
which owns unexpected-failure logging and public error translation. Expected
validation, missing-resource, and cancellation errors do not emit error records.
SSE owns failures after streaming starts: subscription failures emit a generic
stream event and retain diagnostics in logs; write failures stop the stream.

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

Use Temporal's in-memory test environment and virtual time to verify
coordination, substituting the remote-agent boundary. Protocol tests should use
the official client against local SDK servers. This keeps ordinary verification
deterministic and independent of a deployed agent system.

The default messaging tests compose native MCP, an official local A2A
server/client, application services, and production workflows/activities in
Temporal SDK test environments. They verify all four dedicated tool pairs,
separate expert sessions, cross-expert and cross-item response isolation, frozen
targets after configuration changes, and the missing-item guard, JWT-derived
foreman binding, references recorded before return, pending and free-form
completed answers, correct expert-session reuse after rebuilding the
HTTP/application layer, selected old-response retrieval, and explicit
completion.

The opt-in smoke uses real Temporal with fake agents. It stops/restarts the SDK
worker after a send is recorded, then verifies retained references, response
retrieval, and continued expert-session routing. It does not establish OS
process restart behavior, live model behavior, or deployment compatibility.

```sh
# Installed Temporal CLI (tested with 1.10.0); no implicit download:
RUN_TEMPORAL_SMOKE=1 TEMPORAL_CLI=/absolute/path/to/temporal \
  go test ./tests/integration -run TestTemporalMessagingWorkerRestart -count=1 -v
# Or a dedicated existing test service/namespace, with no other Briquettes workers:
RUN_TEMPORAL_SMOKE=1 TEMPORAL_SMOKE_ADDRESS=localhost:7233 TEMPORAL_NAMESPACE=default \
  go test ./tests/integration -run TestTemporalMessagingWorkerRestart -count=1 -v
```

The opt-in test skips before creating infrastructure unless enabled. It starts a
disposable dev server through Temporal's SDK only when an existing CLI path is
available. The existing-service option uses Briquettes's normal task queue;
use a dedicated namespace to avoid another deployment consuming test work.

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

The default suite composes native MCP, application services, the production
work-item workflow/activities in Temporal's in-memory environment, and local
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
npm --prefix web test -- --run
npm --prefix web run build
```

`generate` derives frontend transport types from the same OpenAPI contract as the
Go generator. Commit both generated outputs with contract edits; CI checks their
reproducibility. Frontend tests substitute network I/O and cover expert navigation,
read-only expert transcripts, immediate ordinary sends, inline rejection and
uncertain-delivery recovery, first-message creation/navigation, identity
reconciliation across omitted transcript content, newer-draft ownership across
creation and leaving/reopening a conversation, consumed edit recovery across
composer remounts, destination-draft conflicts, stream reconciliation/reconnection,
work-lane navigation, cancellation confirmation, and
structural accessibility through axe. Automated DOM checks do not establish visual
contrast, screen-reader behavior, or real mobile-browser layout.

The Go integration journey composes production HTTP handlers, conversation
services, official local A2A/session protocol fixtures, native MCP, and the
Temporal in-memory environment. It exercises creation/discovery, message history,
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
