# Configurable software factory

A small Go application for serial, YAML-defined workflows on Temporal. HTTP and
A2A submit executions; ordinary activities handle Git and GitHub CI; selected
steps run Codex or Claude with workflow-defined instructions.

![Briquettes dashboard showing repository executions, workflow activity, and recorded agent output](docs/images/dashboard.png)

<details>
<summary>Create a workflow execution</summary>

![New workflow execution dialog with workflow selection, task instructions, and a working branch](docs/images/new-workflow-run.png)

</details>

## Workflow, plan, and execution

A workflow defines the process. Every submission saves a plan containing the
selected repository/workflow and supplied inputs, then starts an execution with
frozen resolved configuration and inputs. Plans are stored now; editing and plan
navigation are future work. A plan can be referenced by multiple executions.

POST `/api/executions` returns `execution_id`, `plan_id`, and `status_url` after
execution acceptance. Reusing an execution ID recovers that saved submission,
including after a lost response; it does not create another plan or execution.
If start cannot be confirmed, the error includes those identities for an
explicit same-ID retry. Saved-but-not-started work is not automatically
dispatched on API restart. An execution ID retained by the execution engine for
another plan returns 409; choose a new ID. A reset must never attach a fresh
plan to an old execution.

Execution lists show recorded state. Detail composes current execution
observations with retained facts in the backend. One SSE connection per selected
execution carries application-state snapshots and ordered agent output.
Submission requires `DATABASE_URL`; plan persistence does not depend on event
capture authentication.

Run migrations before starting the API; Compose runs them automatically. See
[storage and recovery](docs/operations/storage-and-recovery.md) for database
setup and backups.

## Run locally with Docker Compose

You can run the entire stack locally with Docker Compose. Install Docker with
Compose 2.24.4 or newer and start the Docker daemon; host Go and Node.js
installs are not required for this setup.

For first-time setup, from the repository root:

```sh
cp .env.example .env
# Set GH_TOKEN in .env for GitHub PR and CI operations.
# Review config/factory.yaml for repositories, models, and provider connections.
docker compose up --build -d --wait
```

Open the **dashboard at <http://localhost:8000/>** and select **New execution**
to submit work. The Temporal UI is at <http://localhost:8233>.

Compose starts PostgreSQL, applies the service database migrations, and runs
Temporal, the API/dashboard, the orchestrator, and development/GitHub workers.
Gateways are optional. The checked-in deployment uses example model and MCP
gateways from [config/factory.yaml](config/factory.yaml) and a Git proxy
configured through `GIT_PROXY_BASE_URL`. To execute real work, either use those
reachable services or configure your own direct connections and credentials. See
[Configure agents and submit work](#configure-agents-and-submit-work) below, or
use the [isolated mock demonstration](#run-the-isolated-mock-demonstration) to
exercise the workflow without model or GitHub calls.

Stop the stack while keeping its database, artifacts, and worker workspaces:

```sh
docker compose down
```

## Execution overview

Start with [How briquettes works](docs/how-it-works.md) for architecture,
workflow, and recovery diagrams, plus the boundaries between retries, sessions,
and persistent workspaces.

A **step** is a configured graph node: its YAML chooses a `type`, worker,
inputs, routes, and execution limits. A **step type** owns its input/output
contract and execution behavior. An **activity** performs one independently
retried effect. Each configured step invokes one business activity. Preparation,
agent work, commit, and push are separate configurable steps. Multiple steps can
use the same type with different inputs and agent settings.

Agent types are `agent.implement`, `agent.review`, and `agent.report`. Their
owning packages live under `internal/workflows/steps/agent`; they share the
agent briquettes, harness adapters, and supported model/tool settings.

The example [software-change
workflow](config/workflow-templates/software-change.yaml) runs:

```text
prepare → implement → commit → push → PR → CI → review → approved
              ↑                           │       │
              └──────── feedback ──────────┴───────┘
```

Revisions are bounded. Infrastructure failures retry only the failed step's
activity. Agent steps leave changes uncommitted; commit and push are explicit
steps. Implementer and reviewer share the workflow's `working` directory and separate
retained conversations. The manager saves and restores that execution state as
steps move between development workers. The graph
controls any publication or CI after review; approval adds no implicit commit.
CI polls use durable Temporal timers and inspect the exact configured SHA.
Absent or unfinished checks remain pending; all reported checks must succeed.
This simple gate cannot detect expected checks GitHub has not reported.

There is one CI activity, `InspectGitHubCIV1`, which accepts the candidate.
Workflow, event, and required-job selection are not supported.

Deployment configuration owns repositories, workers, and named workflows in
[config/factory.yaml](config/factory.yaml). Reusable graphs and default inline
instructions live in [config/workflow-templates/](config/workflow-templates/).
Each repository workflow selects a `template` and may replace instructions by
agent step ID. Several named workflows can use one template for different
purposes. Target repositories do not need workflow YAML or instruction Markdown
files. Compose mounts configuration read-only; Kubernetes can provide the same
files through ConfigMaps. See the [configuration
contract](docs/workflow-contract.md).

## Configure agents and submit work

The checked-in Codex provider points at
`https://service-01.example.invalid/llm/codex/v1`; the example Git rewrite points
at `https://service-01.example.invalid/git/`. Set `GIT_PROXY_BASE_URL` with a
trailing slash to change it. Submitted and persisted repository URLs remain
canonical GitHub HTTPS URLs.

No gateway service is required by Briquettes. For direct connections:

- Configure the model provider's `url` and `api_key_env` in `config/factory.yaml`
for a compatible endpoint, and supply that credential to the agent workers.
- MCP is optional. Remove the development harness's Trollee tool selection if you do not use
that integration; configure MCP servers only for tools you want to provide.
- For direct GitHub Git access, remove the `GIT_CONFIG_COUNT`,
`GIT_CONFIG_KEY_0`, and `GIT_CONFIG_VALUE_0` rewrite settings from the API and
development services in `compose.yaml`. Supply Git credentials to workers when
cloning or pushing private repositories. Leaving `GIT_PROXY_BASE_URL` empty does
not disable the rewrite: Compose falls back to its example proxy.

Supply `GH_TOKEN` only to the GitHub worker with contents, checks, commit
statuses, and Actions read access, plus pull requests read/write access. The
configured PR operation opens or reuses a PR before CI inspection. The target
repository must trigger checks on PR creation/updates or candidate branch
pushes; the application does not dispatch workflows or reruns.

```sh
docker compose run --rm client \
  --workflow maintenance \
  --repository homelab \
  --branch feature/requested-change \
  --issue-url https://trollee.example/issues/123 --wait \
  --title 'Implement the requested change' \
  --description 'Follow the acceptance criteria in the linked issue.'
```

Use `--a2a` for A2A submission. The software-change example requires `--branch`;
other workflows follow their declared input requirements and defaults. Use
`--title` for the task title and optional `--description` for detailed task
context; positional task text is no longer accepted. The optional issue URL is
explicit prompt context. An agent accesses it only through tools supplied by its
deployment.

Compose starts four independently addressable development workers, a restricted
SSH/rsync helper for each, and one workspace manager. Development SSH keys are
automatically generated once into dedicated control volumes. Agent workers do
not mount these keys. Each worker has one exclusive step session at a time;
workers run steps in parallel. Only the manager's saved copies are the workspace
durability boundary. See [storage and recovery](docs/operations/storage-and-recovery.md).

The session-assigned worker supplies its transfer address; the manager has no
worker inventory or separate configuration file. Optional `WORKSPACE_STORE_ROOT`,
`WORKSPACE_SSH_KEY_FILE`, `WORKSPACE_SSH_KNOWN_HOSTS_FILE` and `WORKSPACE_SSH_PORT`
settings override its storage and SSH defaults. Factory definitions remain under
`config/`; Compose mounts the manager store and SSH files directly.
Keep `WORKSPACE_ROOT=/workspaces` on every worker so native agent conversation
paths remain stable. `WORKER_INSTANCE_ID` identifies the physical instance and
`WORKSPACE_ENDPOINT` names its SSH helper; these do not change logical `WORKER_ID`.
For Kubernetes, use a StatefulSet/headless Service for stable worker addresses,
worker `emptyDir` storage, and one manager PVC. Provision SSH Secrets through your
existing GitOps process; no setup service account or Kubernetes permissions are
needed. To generate files locally:

```sh
sh docker/workspace-bootstrap.sh .workspace-ssh/client .workspace-ssh/host \
  WORKER_HELPER_DNS_NAME
```

Mount the client directory read-only only in the manager, and the host directory
only in helpers. Replace the example host with each helper's real DNS name as
additional arguments. The script generates files only; it does not create
Kubernetes Secrets or contact the cluster.

Factory API: <http://localhost:8000>; Temporal UI: <http://localhost:8233>.

All services use `TEMPORAL_ADDRESS` and `TEMPORAL_NAMESPACE`. The application
defaults to namespace `briquettes`; provision it on your Temporal server
before starting services. The Compose stacks explicitly select the development
server's existing `default` namespace. Keep all clients, including replay tools,
on the same namespace.

## Run the isolated mock demonstration

This stack calls no model or GitHub endpoint. A local bare repository receives
real commits and pushes. A deterministic `gh` fixture simulates pending, failed,
and passing CI; the first push is deliberately rejected once. The integration
test preserves the shared directory through CI/feedback and API outages,
validates explicit commit/push recovery, submits through A2A, and replays
workflow histories. Separate real-Temporal tests verify affinity and explicit
failure on worker/session loss. Docker Compose 2.24.4 or newer is needed for the
override file's `!override` tags.

```sh
docker compose -p briquettes-test -f compose.yaml -f compose.mock.yaml \
  up --build -d --wait
API_SERVICE_TOKEN=local-development-api FACTORY_INTEGRATION=1 go test ./tests/integration -v -timeout 5m
# Stop this test stack while retaining its data:
docker compose -p briquettes-test -f compose.yaml -f compose.mock.yaml \
  down
```

Mock ports are 18000 (API), 17233 (Temporal), and 18233 (UI). Ordinary `go test
./...` skips the Compose-only scenarios unless their environment flags are set;
other scenarios in `tests/integration` run against PostgreSQL 17 through
Testcontainers and require Docker. The nested `tests/fixtures/slug-project`
module deliberately starts with an unimplemented function; acceptance tests run
on the generated candidate.

## Submit over HTTP or A2A

Cancellation, worker ingestion/uploads and `/api/a2a` require `Authorization:
Bearer <API_SERVICE_TOKEN>`. Repository/execution lists, execution status,
detail, agent events/SSE, agent/worker original source records and artifact
downloads are public GET/HEAD reads, alongside `/api/health`,
`/api/service-info`, agent discovery and the dashboard at `/`. Anyone able to
reach these routes can read prompts, output and artifacts. Missing or invalid
credentials on protected operations return 401 with a Bearer challenge. The
agent card advertises the same bearer scheme. Callers use `API_SERVICE_URL` as
their API base URL; `submit --url` overrides that setting. The API uses
`PUBLIC_URL` for advertised links and discovery. The optional `submit` CLI reads
`API_SERVICE_TOKEN` for both REST and A2A, binds it to the configured API
origin, and refuses redirects. Workers use that same service credential for HTTP
publication. Filtering inherited environment variables is not credential
isolation against arbitrary code running in a worker pod.

Compose reads `.env` for its containers; it does not export those values into a
host shell. Export the same configured token before using host clients:

```sh
export API_SERVICE_TOKEN=local-development-api # replace if configured differently
curl -fsS http://localhost:8000/api/executions -H 'Content-Type: application/json' -d '{
  "execution_id": "change-1",
  "repository": "homelab",
  "workflow": "maintenance",
  "inputs": {
    "working_branch": "feature/requested-change",
    "task_title": "Implement the requested change",
    "issue_url": "https://trollee.example/issues/123"
  }
}'
curl -fsS -H "Authorization: Bearer $API_SERVICE_TOKEN" http://localhost:8000/api/executions/change-1
curl -fsS -H "Authorization: Bearer $API_SERVICE_TOKEN" -X POST http://localhost:8000/api/executions/change-1/cancel
```

REST submission and the UI execution action require no authentication for now.
Submission returns 202 after Temporal accepts it. Status exposes
`execution_progress` while running and `execution_result` after completion.
Exhausted revision visits and exhausted operational retries fail the execution.
An explicit `end:<outcome>` route still completes normally. Each visit result
contains its typed exported results. Artifacts download through
`/api/executions/<execution_id>/artifacts/<artifact_id>`.

Reusing a saved execution ID returns its original plan and frozen execution
snapshot, even if the new body differs. An uncertain start can be retried with
that same ID; an ID retained by Temporal for a different plan returns 409.

The A2A agent card is at `/.well-known/agent-card.json`. A2A 0.3 supports
`message/send`, `tasks/get`, and `tasks/cancel`, asynchronously. Supply
`metadata.factory.repository`, `metadata.factory.workflow`, and
`metadata.factory.inputs` in `message/send`. Inputs are explicit in both
transports; message text does not populate `task_title`. Reusing a `messageId`
produces the same execution ID. Result metadata contains the same factory status
as HTTP.

## REST contract and Go client

Edit [api/openapi.yaml](api/openapi.yaml) before changing REST behavior.
Regenerate the checked-in Go types, strict server interfaces/routing, embedded
specification, and public client with the pinned tool using Go 1.27.1, matching
`go.mod`, CI and the container builds:

```sh
go generate ./api
```

Generated code lives in `pkg/factoryapi/api.gen.go`; do not edit it directly. CI
validates the contract and rejects generation changes. The HTTP handlers use
`net/http` and validate requests against the embedded contract. A2A routing and
messages remain owned by the A2A SDK.

Go callers can import `github.com/ember-workbench/briquettes/pkg/factoryapi`:

```go
token := os.Getenv("API_SERVICE_TOKEN")
client, err := factoryapi.NewClient("http://localhost:8000",
    factoryapi.WithHTTPClient(&http.Client{
        Timeout: 45 * time.Second,
        CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
    }),
    factoryapi.WithRequestEditorFn(func(_ context.Context, request *http.Request) error {
        request.Header.Set("Authorization", "Bearer " + token)
        return nil
    }))
if err != nil {
    return err
}
response, err := client.GetExecution(ctx, "change-1")
if err != nil {
    return err
}
defer response.Body.Close()
// Check response.StatusCode before decoding into factoryapi.Execution.
```

The raw client operations return an HTTP response whose body the caller owns.
For artifacts, use `DownloadArtifact`, check the status, stream `response.Body`
to its destination with `io.Copy`, and close it on every path. Convenience
`WithResponses` methods buffer bodies, so prefer raw operations for downloads or
when applying response-size limits. This contract covers the execution API;
execution detail reads are public; ingestion still requires the service
credential.

The REST API and A2A transport use `/api/*`; configure clients and workers with
an origin/base URL such as `http://localhost:8000`, without appending `/api`.
Generated clients add the route prefix. Regenerate/update external clients and
roll the API and worker images together when adopting this route change.
`/.well-known/agent-card.json` stays at its standard discovery path and
advertises `/api/a2a`. `/health` remains a compatibility alias for deployed
health probes; new probes should use `/api/health`. Other former unprefixed API
paths are removed.

## Dashboard

Open <http://localhost:8000/> after starting the stack. `/api/service-info`
returns the JSON service endpoints; `/dashboard` remains a compatible page
alias. Select a configured repository in the navbar; the latest execution opens
automatically after execution detail pages load. Executions stay in the left
sidebar, with saved/live output on the right. Repositories with no executions
remain selectable and show an empty state. New execution in the sidebar or empty
state opens the same workflow-selection dialog, whose fields come from the
selected workflow template's input declarations. Repository and execution URLs
use `/repositories/<id>/executions[/<execution-id>]` and support refresh and
browser back/forward navigation. Desktop navigation and output scroll
independently. Scrolling up pauses following; **Jump to latest** resumes it. The
displayed window retains 2,000 events and explicitly labels omitted earlier
entries. **Jump to top** scrolls to the first retained entry and pauses
following without reloading output.

The workflow timeline shows observed steps/visits and operation attempts,
including repeated visits. It does not draw future configured steps. Expand an
execution to inspect operation state and the most recently observed pending
operations. Live state arrives on the same SSE connection as agent output;
visible pages also refresh over HTTP every five seconds. State frames have no
SSE ID and do not advance the output resume cursor. Collection, processing and
capture warnings remain visible when evidence is incomplete. Session
`capture_status` is `capturing`, `complete`, or `incomplete`; agent acceptance
alone does not finish capture. A collapsed execution-state JSON view exposes the
application projection, without accepted configuration or Temporal history.

Codex messages, command results, file changes and tool events appear when the
provider publishes them; this is not a raw interactive terminal or guaranteed
token-by-token text. Claude messages and tool calls/results use the same
normalized payload contract and dashboard rendering. The dashboard submits
workflows without an embedded credential. Keep `DATABASE_URL` and `API_TOKEN`
configured on the service so event collection starts, and keep workers' service
credentials configured for publication. Execution detail pages are loaded and
sorted in the browser; running executions are listed first, while default
selection uses the newest start time regardless of state.

Agent output is split into chronological visit tabs such as `implement-1` and
`review-1`; retries share a tab. On mobile, choose the visit from the select
above the terminal. The browser session remembers each execution's selected tab
and each tab's reading position. Workflow activity starts collapsed and can be
expanded to see the execution journey. Tabs and output refer to persisted
application visit IDs; current progress resolves only to a stored visit. Source
inspection exposes agent/worker records and excludes Temporal originals.
Recorded occurrence evidence orders visits; see
[ordering](docs/events.md#ordering).

## Configuration and responsibility boundaries

The request root contains configured `repository` and repository-local
`workflow` IDs, optional `execution_id`, and `inputs`. The API resolves the
named workflow's `template`, replaces any configured agent-step instructions,
and injects the repository URL and base branch. Callers cannot override those
two values. The workflow validates required fields, types, defaults, and unknown
inputs before Temporal starts. The software-change template asks the caller for
a required task title and working branch; task description and issue URL are
optional. Both task fields enter coder and reviewer prompts. The task title
supplies the PR title; the implementation summary supplies its body. The
dashboard labels executions with their workflow and execution ID.

Templates may add an optional top-level `description` explaining their purpose
and when to choose them, and a `description` on any input declaration:

```yaml
description: Implement a repository change and submit it for review.
inputs:
  task_title:
    type: string
    required: true
    description: Summarize the desired change in a short action-oriented title.
```

Each description is plain text, limited to 4,096 Unicode characters; YAML block
strings can preserve multiple lines. Existing templates may omit descriptions.
`GET /api/repositories/{repository_id}/workflows` exposes workflow and input
descriptions alongside input types, required flags, and defaults for dashboard
and machine discovery clients, including future MCP consumers. The dashboard
shows complete help beneath each described input and links it to the field for
assistive technology. Text is displayed literally, without HTML or Markdown
execution. Descriptions are informational metadata: they do not grant
permissions, supply executable instructions, or change input validation,
defaults, routing, or execution authorization. Use agent-step `instructions` for
execution guidance, and avoid putting secrets in public discovery metadata.

The API loads `FACTORY_CONFIG` (default `config/factory.yaml`) and
`WORKFLOW_TEMPLATE_DIR` (default `config/workflow-templates`) at startup.
Workers read only `FACTORY_CONFIG` and select their capabilities with
`WORKER_ID`. Worker IDs reference queues, revisions, operations, and workspace
groups in the main config. Restart services after changing their configuration.
Invalid references, unsupported operations, and invalid instruction replacements
fail startup. There is no workflow fetch from the target repository or fallback
catalog.

Configuration is the authority for catalog queries and UI selections, including
repositories with no executions. It does not seed editable database settings.
Each execution freezes repository/workflow/template identity, effective
instructions, normalized inputs, selected workers, and configuration digest.
Config edits do not change accepted executions. The frozen execution retains its
resolved repository URL for existing queries; a future provider identity
integration is outside this change.

Workflow templates own coordination. Factory configuration defines reusable
`harnesses`, named `agents`, provider/MCP connections and worker capabilities.
Harnesses own their native Codex/Claude settings, MCP selection, tools and
native permissions. Agents reference a harness plus model/provider/effort and
reusable instructions. Steps select an agent and task contract independently of
their worker and directory:

```yaml
workspaces:
  working: {worker: development}
steps:
  - id: implement
    type: agent.implement
    agent: implementer
    workspace: working
    conversation: resume
    # Task bindings and routes omitted.
```

Two agents can reuse one harness with different models and instructions. One
worker can run Codex then Claude against the same files. The checked-in defaults
keep both roles on Codex. The factory also includes
`claude-development` and `claude-implementer` using provider `claude` and model
`glm-5.3`. Select it on an agent step with `agent: claude-implementer`; the
worker uses the configured `ANTHROPIC_AUTH_TOKEN` connection. Leave production `AGENT_BACKEND` unset;
`AGENT_BACKEND=mock` is the explicit isolated-test substitution. Credentials are
supplied to workers; factory definitions store their environment-variable names.

Existing model/effort/MCP overrides remain available under `agent_overrides`.
Reusable agent instructions accompany task-specific `with.instructions`.
Repository workflow replacements affect only that step text. All effective
settings are frozen at submission. Native sandbox/approval settings live in
harness configuration and cannot be overridden by a workflow step. Actual
container/OS permissions and available credentials remain deployment-owned. See
the [agent configuration
contract](docs/workflow-contract.md#agent-execution-settings) for native
settings, connection validation and tool-selection behavior.

Workers use `queue`, `revision`, `operations` and `workspace_group`:

```yaml
workers:
  development:
    queue: factory-v1-development
    revision: "1"
    workspace_group: development
    operations:
      - agent.implement
      - agent.review
      - agent.report
      - workspace.prepare
      - git.commit
      - git.push
```

A workspace is identified by `(execution_id, group, name)` and lives at
`WORKSPACE_ROOT/executions/<execution>/<group>/workspaces/<name>/workspace`. The
group is a storage grouping, not an agent identity or security boundary. Steps
selecting the same name share files across visits. Another name provides a
separate directory on the same selected worker. Explicit preparation can create
a clean directory from an exact local commit without pushing; dirty and
untracked source changes are excluded. Retrying an old prepare preserves later
edits, while a new prepare visit explicitly permits refreshing the destination.

One native Temporal session per configured worker per execution pins all that
worker's directories to the selected replica. Multiple execution sessions may
share a worker and interleave activities. Existing activity concurrency remains
one business activity per process; there is no new capacity configuration.
Session completion retains files. Losing the selected worker/session fails the
execution, with no reassignment or automatic directory recreation.

Fresh conversations use temporary native homes. `conversation: resume` retains
the exact native history for that execution/workspace/step. Sharing files or an
agent definition does not merge conversations. Unfinished attempts retry the
same task against preserved files; accepted-answer receipts avoid another model
call. Explicit commit/push activities keep their own receipts and retry
handling. An unchanged commit reuses HEAD. The graph chooses every Git, PR, CI
and review step, including whether anything follows review.

See [How briquettes works](docs/how-it-works.md) for architecture and
[storage and recovery](docs/operations/storage-and-recovery.md) for state-loss
and backup boundaries. The `workspace_owner` field and old inline agent defaults
are removed without aliases. Deploy application and configuration together for
new executions; old histories are not supported by the changed interpreter.

## API service database

`DATABASE_URL` is required by the API. Run `migrate` with the same database URL
before starting the API; startup checks schema compatibility.

Development and CI Compose use `api-db`, database/owner `briquettes_api`,
and the `api-data` volume. `DATABASE_PASSWORD` sets the development password.
For Kubernetes, the service can consume the application URI generated by CNPG
for cluster `briquettes-api-cnpg`, with database/owner
`briquettes_api`. The API reads `API_TOKEN`; outgoing workers and clients
read `API_SERVICE_TOKEN`. Both names carry the same credential value. Compose
maps its single configured `API_TOKEN` value into the appropriate container
variable; workers do not receive database credentials.

`API_TOKEN` authenticates the service independently of the database. Without a
configured token the API serves public viewing, health/discovery and the
dashboard, while protected operations fail closed with 503 and event collection
stays disabled. `DATABASE_URL` is required for the API; all submitted executions
have saved plans. A configured service database is always schema-checked; event
collection starts only when both the pool and token exist.

See [events](docs/events.md) for feature-specific settings and [storage
groupship](docs/operations/storage-and-recovery.md) for recovery.

## Structured logs

API, orchestrator, and worker processes write JSON logs to stdout using
`log/slog`; Temporal SDK logs use the same logger. Container log scraping can
send these records to Loki.

Each HTTP request has its own `request_id`. Once known, validated `execution_id`
and `workflow` fields enrich downstream context-aware logs and the request
completion record. Execution IDs are assigned before configuration resolution.
Activity logs carry `execution_id`, `step_id`, `visit`, `worker_id`,
`worker_revision`, and `workflow_digest`, plus `activity_id`, `activity_type`,
`temporal_run_id` and `attempt` from Temporal. Activity failures preserve the
original error for retry classification. These scopes are rebuilt at process
boundaries from explicit execution/invocation data. Workflow code uses
Temporal's replay-aware logger.

Process stdout/stderr reach their matching container streams independently of
event capture, including Claude. JSON log entries carry base64 bytes in at most
16 KiB input chunks, stream identity, byte offset and available
execution/session correlation. Codex, Claude, and mock originals, supplied
context, final answers and acceptance outcomes reach the API through
authenticated HTTP. See [events](docs/events.md) for capture and live output,
and [storage and recovery](docs/operations/storage-and-recovery.md) for
persistence and backups.

## Verify

```sh
node --test internal/api/dashboard/*.test.mjs
npm --prefix internal/api/dashboard/artwork ci --ignore-scripts
npm --prefix internal/api/dashboard/artwork run check
go generate ./api
git diff --exit-code -- api pkg/factoryapi
go fix -diff -embedlit ./...
go test -p 1 ./...
go test -race -p 1 ./internal/... ./pkg/... ./cmd/...
golangci-lint run ./...
docker compose config --quiet
```

The shared worker image includes Git, `gh`, Go, Node.js/npm, curl, and the Codex
and Claude CLIs. Deployment manifests can select an extended image when a worker
needs additional runtimes. Mount configuration read-only and supply a writable
private workspace PVC. API artifacts have their own volume; workers keep
receipts and the outbox inside their private workspace volumes. Workers create
their directories themselves; no init container is required. Native CLIs run
noninteractively with fresh or explicitly retained private session homes.
Relative and dangling source symlinks are supported when their resolved targets
remain inside the source tree; escaping links are rejected.

GitHub Actions runs the [CI workflow](.github/workflows/ci.yml) on pull request
creation/updates/reopening and pushes to `main`, using the same self-hosted
runner scale set as Trollee. Pull requests that change only files under `docs/`
complete the `test` check after checkout and change detection, without running
tests or image builds. The workflow still reports a result so required checks do
not stay pending. Changes to `README.md` or any other path run the full
pipeline; pushes to `main` do too. Each PR update has its own concurrency group,
so a newer push, including a docs-only push, does not cancel running CI or
replace queued work from earlier updates. Main pushes retain their shared
concurrency group. Formatting, generated-contract checks, frontend checks and
one full golangci-lint pass run in the quality entry of the same matrix as Go
tests, race checks and integration tests. All four entries can start after change
detection; a failure in any entry cancels the other entries. Test commands disable their
implicit vet pass. The `test` check collects all results and
fails if any required branch fails or is cancelled; image publication waits for
that check. Go package execution remains serialized within each test job because
database-owning packages share a Testcontainers reaper session. Cross-layer
HTTP/database and capture-processing scenarios live under `tests/integration`;
focused repository I/O tests remain with the repositories. `scripts/ci-go.sh`
runs Go tests, race checks and vet in a Go container beside the Docker daemon,
with its Unix socket mounted for Testcontainers, matching Trollee's backend
tests. With no arguments it runs the full Go test suite; `test`, `race`, and `vet`
select individual checks. CI runs golangci-lint directly on the Actions briquettes
using `golangci/golangci-lint-action@v9`, pinned to linter v2.15.0.
For local lint checks, install that same version. It runs its standard linters
(including govet, errcheck, staticcheck and unused) plus Revive’s `var-naming`
rule across all packages and tests, without an existing-issues baseline.
Generated code is excluded from lint; our OpenAPI generator uses
`ToCamelCaseWithInitialisms` so generated Go names follow `ID`/`URL` casing
while JSON field names stay unchanged.
Test scripts omit passing Go package summaries;
integration tests run without `-v`, retaining diagnostics on failure. Formatting and generation checks run on the
Actions briquettes. The [integration script](scripts/ci-integration.sh) builds the
application and runs mock recovery/replay beside the Docker daemon, so remote
Docker needs no checkout bind mounts or host port forwarding. Each run and
Docker job owns separate images, volumes and network resources; cleanup never
prunes the shared daemon. Mock GitHub CI polls every second; the recovery test
explicitly holds its branch pending until the API is stopped, preserving the
outage/outbox scenario without a fixed 30-second window.

Both test controllers retain compiled Go packages in the Docker volume
`briquettes-go-build-cache` (`GO_BUILD_CACHE_VOLUME` overrides its name).
The integration Compose project treats this volume as external, so ordinary
cleanup preserves it. `-count=1` still executes tests on every run. Application
image compilation uses a separate BuildKit cache mount. Caches stay on their
respective daemon/builder; switching builders or pruning caches makes the next
build cold.

Go test controllers default to 2 CPUs and 3 GiB RAM, with swap disabled. Override
these with `GO_TEST_CPUS` and `GO_TEST_MEMORY`; `GO_TEST_GOMEMLIMIT` defaults to
`768MiB` per Go process and is a soft runtime memory target. Vet uses at most
two concurrent package operations (`GO_VET_PARALLELISM`). Image builds also
limit Go package compilation to two (`GO_BUILD_PARALLELISM` build argument)
and use `GOMAXPROCS=2`. These compiler settings reduce demand but are not a
hard limit on BuildKit itself.

Integration services default to 0.5 CPU and 256 MiB each (`CI_SERVICE_CPUS`,
`CI_SERVICE_MEMORY`). API and development workers use 512 MiB
(`CI_API_MEMORY`, `CI_DEVELOPMENT_MEMORY`); Temporal uses 1 CPU/768 MiB
(`CI_TEMPORAL_CPUS`, `CI_TEMPORAL_MEMORY`), and the workspace manager uses
1 CPU/512 MiB (`CI_WORKSPACE_CPUS`, `CI_WORKSPACE_MEMORY`). Testcontainers
PostgreSQL instances use 0.5 CPU/256 MiB. These are per-container budgets, not
an aggregate host limit across concurrent workflow runs. Resource overrides
for Actions can be supplied through job/workflow environment settings.

After tests pass, same-repository PRs publish the shared runtime image with
`dev-pr-<number>-<short-sha>` and `sha-<short-sha>` tags. Main publishes
`0.<run-number>.0`, `latest`, and `sha-<short-sha>`, matching homelab-images'
tag pattern. Fork PRs run tests and image-build validation without publishing.
The registry/image path and briquettes label are defined in the workflow. Registry
access follows Trollee's existing no-login setup; tests need no model, GitHub,
or registry credentials. Verbose build/integration output is printed only on
failure. Reproduce the integration job locally with `TEST_NAMESPACE=local-check
scripts/ci-integration.sh`.

### Upgrading contracts

Upgrade API, orchestrator, workers, CLI and workflow configuration together.
There are no compatibility aliases or replay/resumption guarantees for older
contracts.

The example checks CI before review and ends on approval. Review does not
implicitly commit or push. Any later publication or CI must be configured as
explicit steps; checks always describe their exact candidate SHA.

Dashboard installation and icon generation are documented in
[internal/api/dashboard/README.md](internal/api/dashboard/README.md).
