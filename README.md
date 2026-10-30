# Configurable software factory

A small Go application for serial, YAML-defined workflows on Temporal. HTTP and
A2A submit executions; ordinary activities handle Git and GitHub CI; selected steps run
Codex or Claude with workflow-defined instructions.

![Briquettes dashboard showing repository executions, workflow activity, and recorded agent output](docs/images/dashboard.png)

<details>
<summary>Create a workflow execution</summary>

![New workflow execution dialog with workflow selection, task instructions, and a working branch](docs/images/new-workflow-run.png)

</details>

## Workflow, plan, and execution

A workflow defines the process. Every submission saves a plan containing the
selected repository/workflow and supplied inputs, then starts an execution with frozen
resolved configuration and inputs. Plans are stored now; editing and plan
navigation are future work. A plan can be referenced by multiple executions.

POST `/api/executions` returns `execution_id`, `plan_id`, and `status_url` after execution
acceptance. Reusing an execution ID recovers that saved submission, including after a
lost response; it does not create another plan or execution. If start cannot be
confirmed, the error includes those identities for an explicit same-ID retry.
Saved-but-not-started work is not automatically dispatched on API restart.
A execution ID retained by the execution engine for another plan returns 409; choose a
new ID. A reset must never attach a fresh plan to an old execution.

Execution lists show recorded state. Detail composes current execution observations
with retained facts in the backend. SSE continues delivering recorded/live
output, not a new stream of execution-state notifications. Submission requires
`DATABASE_URL`; plan persistence does not depend on event capture authentication.

Migration **000006 is a breaking format cutover**. Stop old producers and start
workers with empty outboxes before applying it. It clears format-dependent plans,
executions, events and projections, preserving the publication counter. Existing
SQL migrations remain immutable. Migration **000007** adds the requested additional
data reset, preserves the publication counter, and is required by the API.
See [events and migration details](docs/events.md).

## Run locally with Docker Compose

You can run the entire stack locally with Docker Compose. Install Docker with
Compose 2.24.4 or newer and start the Docker daemon; host Go and Node.js installs
are not required for this setup.

For first-time setup, from the repository root:

```sh
cp .env.example .env
# Set GH_TOKEN in .env for GitHub PR and CI operations.
# Review config/factory.yaml for repositories, models, and provider connections.
docker compose up --build -d --wait
```

Open the **dashboard at <http://localhost:8000/>** and select **New execution** to submit
work. The Temporal UI is at <http://localhost:8233>.

Compose starts PostgreSQL, applies the service database migrations, and runs
Temporal, the API/dashboard, the orchestrator, and coder/reviewer/GitHub workers.
Gateways are optional. The checked-in deployment uses example model and MCP
gateways from [config/factory.yaml](config/factory.yaml) and a Git proxy configured
through `GIT_PROXY_BASE_URL`. To execute real work, either use those reachable
services or configure your own direct connections and credentials.
See [Configure agents and submit work](#configure-agents-and-submit-work)
below, or use the [isolated mock demonstration](#run-the-isolated-mock-demonstration)
to exercise the workflow without model or GitHub calls.

Stop the stack while keeping its database, artifacts, and worker workspaces:

```sh
docker compose down
```

## Execution overview

Start with [How briquettes works](docs/how-it-works.md) for architecture,
workflow, and recovery diagrams, plus the boundaries between retries, sessions,
and persistent workspaces.

A **step** is a configured graph node: its YAML chooses an operation, worker,
inputs, routes, and execution limits. An **operation** defines the supported work
and its input/output contract. An **activity** performs one independently retried
effect. Implementation and review each complete one step through four activities:
checkout → agent → commit → push. Report steps run without that Git sequence.
Different configured steps can reuse the same operation with different inputs
and instructions.

The example [software-change workflow](config/workflow-templates/software-change.yaml) runs:

```text
implement → PR → CI → review → approved
    ↑            │       │
    └────────────┴───────┘ feedback + exact candidate
```

Revisions are bounded. Infrastructure failures retry only the failed activity;
coding and review retries do not repeat successful preparation. Commit and push are fixed completion
activities for both agent modes, with independent retries. A reviewer may edit files;
its published changes return to a fresh coder visit when the configured review
route requests revisions. The template ends on review approval; authors control
any additional CI gates. CI inspections return pending and the
workflow waits using durable Temporal timers. The CI activity inspects reported check runs, suites, and commit statuses for
the exact candidate SHA. Absent or unfinished checks remain pending; all
reported checks must succeed. This simple gate cannot detect expected checks
that GitHub has not reported.

There is one CI activity, `InspectGitHubCIV1`, which accepts the candidate.
Workflow, event, and required-job selection are not supported.

Deployment configuration owns repositories, workers, and named workflows in
[config/factory.yaml](config/factory.yaml). Reusable graphs and default inline
instructions live in [config/workflow-templates/](config/workflow-templates/).
Each repository workflow selects a `template` and may replace instructions by
agent step ID. Several named workflows can use one template for different purposes.
Target repositories do not need workflow YAML or instruction Markdown files.
Compose mounts configuration read-only; Kubernetes can provide the same files
through ConfigMaps. See the [configuration contract](docs/workflow-contract.md).

## Configure agents and submit work

The checked-in Codex provider points at
`https://service-01.example.invalid/llm/codex/v1`; the example Git rewrite points at
`https://service-01.example.invalid/git/`. Set `GIT_PROXY_BASE_URL` with a trailing
slash to change it. Submitted and persisted repository URLs remain canonical
GitHub HTTPS URLs.

No gateway service is required by Briquettes. For direct connections:

- Configure the model provider's `url` and `api_key_env` in `config/factory.yaml`
  for a compatible endpoint, and supply that credential to the agent workers.
- MCP is optional. Remove the coder's Trollee tool selection if you do not use
  that integration; configure MCP servers only for tools you want to provide.
- For direct GitHub Git access, remove the `GIT_CONFIG_COUNT`,
  `GIT_CONFIG_KEY_0`, and `GIT_CONFIG_VALUE_0` rewrite settings from the API, coder,
  and reviewer services in `compose.yaml`. Supply Git credentials to workers
  when cloning or pushing private repositories. Leaving `GIT_PROXY_BASE_URL`
  empty does not disable the rewrite: Compose falls back to its example proxy.

Supply `GH_TOKEN` only to the GitHub worker with contents, checks, commit statuses,
and Actions read access, plus pull requests read/write access. The configured
PR operation opens or reuses a PR before CI inspection. The target repository
must trigger checks on PR creation/updates or candidate branch pushes; the
application does not dispatch workflows or reruns.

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
other workflows follow their declared input requirements and defaults.
Use `--title` for the task title and optional `--description` for detailed task
context; positional task text is no longer accepted.
The optional issue URL is explicit prompt
context. An agent accesses it only through tools supplied by its deployment.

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
test restarts the coder, checks its preserved workspace, validates the final
candidate, submits the coding workflow through A2A, and replays workflow histories.
Docker Compose 2.24.4 or newer is needed for the override file's `!override` tags.

```sh
docker compose -p briquettes-test -f compose.yaml -f compose.mock.yaml \
  up --build -d --wait
API_SERVICE_TOKEN=local-development-api FACTORY_INTEGRATION=1 go test ./tests/integration -v -timeout 5m
# Stop this test stack while retaining its data:
docker compose -p briquettes-test -f compose.yaml -f compose.mock.yaml \
  down
```

Mock ports are 18000 (API), 17233 (Temporal), and 18233 (UI). Ordinary `go test
./...` skips this integration test. The nested `tests/fixtures/slug-project` module deliberately starts
with an unimplemented function; acceptance tests run on the generated candidate.

## Submit over HTTP or A2A

Cancellation, worker ingestion/uploads and `/api/a2a` require
`Authorization: Bearer <API_SERVICE_TOKEN>`. Repository/execution lists, execution status,
detail, events/SSE, original source records and artifact downloads are public
GET/HEAD reads, alongside `/api/health`, `/api/service-info`, agent discovery and the dashboard at `/`.
Anyone able to reach these routes can read prompts, output and artifacts.
Missing or invalid credentials on protected operations return 401 with a Bearer
challenge. The agent card advertises the
same bearer scheme. Callers use `API_SERVICE_URL` as their API base URL; `submit --url` overrides
that setting. The API uses `PUBLIC_URL` for advertised links and discovery.
The optional `submit` CLI reads `API_SERVICE_TOKEN` for both REST and
A2A, binds it to the configured API origin, and refuses redirects. Workers use
that same service credential for HTTP publication. Filtering inherited environment
variables is not credential isolation against arbitrary code running in a worker
pod.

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
An explicit `end:<outcome>` route
still completes normally. Each visit result contains its typed exported results.
Artifacts download through `/api/executions/<execution_id>/artifacts/<artifact_id>`.

Reusing a saved execution ID returns its original plan and frozen execution snapshot,
even if the new body differs. An uncertain start can be retried with that same ID;
an ID retained by Temporal for a different plan returns 409.

The A2A agent card is at `/.well-known/agent-card.json`. A2A 0.3 supports
`message/send`, `tasks/get`, and `tasks/cancel`, asynchronously. Supply
`metadata.factory.repository`, `metadata.factory.workflow`, and `metadata.factory.inputs` in `message/send`.
Inputs are explicit in both transports; message text does not populate `task_title`.
Reusing a `messageId` produces the same execution ID. Result metadata contains the same
factory status as HTTP.

## REST contract and Go client

Edit [api/openapi.yaml](api/openapi.yaml) before changing REST behavior. Regenerate
the checked-in Go types, strict server interfaces/routing, embedded specification,
and public client with the pinned tool using Go 1.27.1, matching `go.mod`, CI
and the container builds:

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
execution detail reads are public; ingestion still requires the service credential.

The REST API and A2A transport use `/api/*`; configure clients and workers with
an origin/base URL such as `http://localhost:8000`, without appending `/api`.
Generated clients add the route prefix. Regenerate/update external clients and
roll the API and worker images together when adopting this route change.
`/.well-known/agent-card.json` stays at its standard discovery path and advertises
`/api/a2a`. `/health` remains a compatibility alias for deployed health probes;
new probes should use `/api/health`. Other former unprefixed API paths are removed.

## Dashboard

Open <http://localhost:8000/> after starting the stack. `/api/service-info` returns
the JSON service endpoints; `/dashboard` remains a compatible page alias. Select a configured
repository in the navbar; the latest execution opens automatically after execution detail
pages load. Executions stay in the left sidebar, with saved/live output on the right.
Repositories with no executions remain selectable and show an empty state. New execution in
the sidebar or empty state opens the same workflow-selection dialog, whose fields
come from the selected workflow template's input declarations. Repository and
execution URLs use `/repositories/<id>/executions[/<execution-id>]` and support refresh and
browser back/forward navigation. Desktop navigation and output scroll independently. Scrolling up pauses
following; **Jump to latest** resumes it. The displayed window retains 2,000
events and explicitly labels omitted earlier entries. **Jump to top** scrolls to
the first retained entry and pauses following without reloading output.

The workflow timeline shows observed steps/visits and operation attempts, including
repeated visits. It does not draw future configured steps. Expand an execution to
inspect operation state and the most recently observed pending operations. Live
status and stored detail refresh every five seconds while visible. Collection, processing and
capture warnings remain visible when evidence is incomplete.

Codex messages, command results, file changes and tool events appear when the
provider publishes them; this is not a raw interactive terminal or guaranteed
token-by-token text. Claude messages and tool calls/results use the same normalized
payload contract and dashboard rendering. The dashboard submits workflows without an embedded credential. Keep `DATABASE_URL` and `API_TOKEN`
configured on the service so event collection starts, and keep workers' service
credentials configured for publication. Execution detail pages are loaded and sorted
in the browser; running executions are listed first, while default selection uses the
newest start time regardless of state.

Agent output is split into chronological visit tabs such as `implement-1` and
`review-1`; retries share a tab. On mobile, choose the visit from the select above
the terminal. The browser session remembers each execution's selected tab and each tab's
reading position. Workflow activity starts collapsed and can be expanded to see
the execution journey. Recorded visits use original Temporal chronology; see
[history ordering](docs/history-ordering.md) for ordering behavior.

## Configuration and responsibility boundaries

The request root contains configured `repository` and repository-local `workflow`
IDs, optional `execution_id`, and `inputs`. The API resolves the named workflow's
`template`, replaces any configured agent-step instructions, and injects the
repository URL and base branch. Callers cannot override those two values. The
workflow validates required fields, types, defaults, and unknown inputs before
Temporal starts. The software-change template asks the caller for a required task title and working
branch; task description and issue URL are optional. Both task fields enter coder
and reviewer prompts. The task title supplies the PR title; the implementation
summary supplies its body. The dashboard uses the task title as the run label.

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
`WORKFLOW_TEMPLATE_DIR` (default `config/workflow-templates`) at startup. Workers
read only `FACTORY_CONFIG` and select their capabilities with `WORKER_ID`.
Worker IDs reference queues, revisions, operations, and workspace owners in the
main config. Restart services after changing their configuration. Invalid
references, unsupported operations, and invalid instruction replacements fail
startup. There is no workflow fetch from the target repository or fallback catalog.

Configuration is the authority for catalog queries and UI selections, including
repositories with no executions. It does not seed editable database settings. Each
execution freezes repository/workflow/template identity, effective instructions,
normalized inputs, selected workers, and configuration digest. Config edits do
not change accepted executions. The frozen execution retains its resolved repository URL for existing
queries; a future provider identity integration is outside this change.

Workflow templates own coordination. Factory configuration can define agent model
providers, MCP connections, and worker defaults; agent steps may override model,
reasoning effort, and tool selection from the MCP catalog. Effective
settings are frozen with each execution. See the [factory settings](config/factory.yaml)
and [configuration contract](docs/workflow-contract.md#agent-execution-settings).
Credentials, sandbox policy, and storage remain deployment-owned.

Configured agent settings support Codex, Claude and the mock harness. The worker's
`AGENT_BACKEND` must match its configured harness, except that mock workers can
execute configured runs without external calls. Changing only `CODER_BACKEND` or `REVIEWER_BACKEND`
in `.env` does not switch a worker configured with `agent.harness: codex` to Claude.

The factory catalog names the existing provider `codex` and adds `claude` at
`https://service-01.example.invalid/llm/ollama`. To switch a worker, set its factory
agent `harness: claude`, `provider: claude`, and `model: glm-5.3`, and set the
matching deployment backend (`CODER_BACKEND=claude` or `REVIEWER_BACKEND=claude`).
Claude accepts omitted effort or low/medium/high/xhigh. Compose supplies the
gateway placeholder `ANTHROPIC_AUTH_TOKEN=ollama`; configured Claude invocations
use an empty `ANTHROPIC_API_KEY`. The gateway already handles upstream credentials.
Existing worker defaults stay on Codex.

This rollout deliberately breaks the normalized event payload contract and uses
a one-time destructive [format-cutover migration](docs/events.md#configuration-and-migrations).
Drain existing work/outboxes and deploy the matching services together. No old
event translation or repair layer is retained.

The GitHub worker runs PR and CI operations without an agent harness. Agent workers
run typed implementation, review, and report operations. Configured Codex invocations
generate private native settings per attempt instead of copying mounted TOML.
`AGENT_NATIVE_CONFIG_DIR`, `AGENT_MODEL`, and `OPENAI_BASE_URL` remain legacy
fallbacks for executions without frozen settings; `AGENT_PASS_ENV` permits extra
environment variables.
Each invocation receives a fresh native session home.

Native execution settings are configured per worker in `factory.yaml`, separately
from the existing MCP `agent.tools` map. For example:

```yaml
workers:
  coder:
    agent:
      harness: codex
      provider: codex
      model: gpt-6.1-sol
      codex:
        approval_policy: never
        sandbox_mode: danger-full-access
        multi_agent: true
  reviewer:
    agent:
      harness: claude
      provider: claude
      model: glm-5.3
      claude:
        tools: [default]
        permission_mode: bypassPermissions
```

These are the defaults when the matching block is omitted. Implementation and
review both have normal built-in tools and delegation available. A Claude tool
list can select named built-ins; `tools: []` disables them. Use Codex
`sandbox_mode: read-only` when filesystem read-only enforcement is required.
Claude review instructions do not impose a filesystem sandbox. Settings are
validated at startup and frozen per execution; workflow steps cannot override
execution policy. Full access relies on the worker/container boundary. Claude
bypass mode also bypasses per-tool MCP approvals: gateway authorization is a
separate concern. See the [configuration contract](docs/workflow-contract.md)
for supported values, compatibility and precedence.

Templates use `with.instructions.value` for default inline instructions. A named
repository workflow can replace these under `instructions.<step-id>`; omitted
steps keep their defaults. Only existing agent steps accept replacements. Templates reject `instruction_files`; instructions are frozen as text.

A workspace is identified by `(execution_id, owner_id, step_id, visit)`. Its path is
`WORKSPACE_ROOT/executions/<execution>/<owner>/visits/<hash>/workspace`, where `<hash>` is
16 hexadecimal characters derived from the full identity. `identity.json` stores
the full identity so mismatches fail. Each new configured step visit gets a fresh
directory; retries of the same visit retain partial files, dependencies, and
recovery records. Report visits also get fresh directories.

Implementation and review privately run checkout → agent → commit → push, with
an independent retry boundary for each phase and one explicit workspace reference
throughout. The checkout pins an exact source before publishing initialization;
agents verify that source without fetching or replacing retry edits. Public YAML
cannot configure checkout, commit, or push as separate steps or pass local paths.
Implementation binds repository/base/working branch and an optional candidate;
review binds a required candidate and optional matching passed CI report.

The source repository always lives in `workspace/`. Visit metadata, accepted
answers, intents, and reviewer `notes/` live beside it. Notes survive retries
of that visit; they are not carried into another visit. A filesystem lock
serializes writers for one visit. Deployments own durable volumes and fencing.
Coder and reviewer have separate volumes and exchange published Git references,
never local paths or implicit workspace mutations. CI echoes its inspected
candidate so a configured rejection edge can pass that SHA into a new coder visit.

Implementation and review agents propose a structured summary and commit title.
Review also returns its approval decision and feedback, and may edit the candidate.
After the agent answer is durably accepted, the orchestrator always schedules
mechanical commit and push activities on that worker, each with its own retry
boundary. Neither operation invokes AI; a commit/push failure does not rerun the
agent. Workflow YAML cannot configure, omit, or reorder those completion activities.
Report-only agents do not commit or push. A no-change completion creates an empty commit.
The worker formats each message as the agent's `commit_title`, a blank line,
`Summary:`, and the summary, followed by a `Review feedback:` section when present.
Commit retries recover the same commit rather than creating another child.
The completed step exports `candidate`, `commit_title`, and `working_branch`
alongside the agent's summary and review feedback. The candidate carries the exact
commit SHA for checks. Commit verifies a clean worktree, while ignored build
products may remain. No full-worktree archive or Git bundle is created.

Branch checkouts use a depth-one, single-branch clone without tags. Exact-candidate
checkouts start at depth two and increase the bounded fetch depth only as needed
to prove baseline ancestry, up to 4096 commits; they fail if that proof cannot be
established within the limit. Configuration loading requires no Git fetch.

Accepted answers and prepared commit intents live beside the visit workspace
on its PVC. After an agent interruption, a fresh session sees partial edits. After
an answer is accepted, retries skip the agent and recover the prepared commit. Its
SHA is recorded and pinned in the existing Git object database before the branch
moves; a retry recognizes the same commit after a lost reply. Unexpected edits or
branch movement fail without overwriting work. `github.pr.create` reconciles an
existing matching open PR before creating one and exports its URL. A retry after
a lost response reuses the created PR. Closed, ambiguous, or mismatched PRs fail
explicitly. Its placement is controlled by workflow YAML.

| Package | Responsibility |
| --- | --- |
| `cmd/*` | Executable composition roots and resource ownership |
| `internal/api` | HTTP composition of protocol handlers, middleware and dashboard |
| `internal/api/handlers/{rest,a2a,middleware}` | Protocol translation, request validation and HTTP access/logging |
| `internal/api/dashboard` | Embedded dashboard, assets, artwork and frontend tests |
| `internal/api/auth` | Shared bearer protocol and credential setting names |
| `internal/api/services/executions` | Submission, status, cancellation and detail presentation |
| `internal/api/services/catalog` | Configured repository/workflow listing and pagination |
| `internal/api/repositories/{executions,events}` | Focused SQL repositories and atomic persistence operations |
| `internal/api/database` | Connection configuration, pool opening and ordered migrations |
| `internal/workflows/catalog` | Deployment configuration and named workflow resolution |
| `internal/workflows/definition` | Strict YAML and graph/input validation |
| `internal/workflows/plans`, `internal/workflows/executions` | Saved intent, frozen execution and results |
| `internal/workflows/orchestrator` | Graph traversal, routes, visits, retries and polling |
| `internal/workflows/steps/{implement,review,report,githubci,githubpr}` | Typed inputs/results, validation, execution and activity registration |
| `internal/workflows/agentinvocation` | Agent invocation capture and activity heartbeat |
| `internal/agent`, `internal/harness` | Generic agent execution and native CLI adapters |
| `internal/agent/config` | Agent settings, validation and runtime resolution |
| `internal/worker` | Temporal worker admission, lifecycle and shutdown |
| `internal/workflows/steps/codevisit` | Published candidate contract, preparation/recovery, phase activities and checkout/agent/commit/push sequence |
| `pkg/git`, `pkg/github`, `pkg/process` | Reusable Git commands, GitHub identifiers and process supervision |
| `internal/events`, `internal/events/temporal` | Event interpretation and Temporal collection adapter |
| `internal/workspace`, `internal/artifact`, `internal/capture` | Leases, immutable output/receipts and worker outbox delivery |

Each concrete step owns its prompt and response schema. It supplies a complete
prompt to the generic agent; the agent does not branch on workflow roles. Steps
compose through declared outputs and typed bindings. Required configuration and
routing are validated before dispatch; shared code does not infer a review loop.
Activities are Temporal retry boundaries within the owning step. The API resolves
workflows and passes inputs through their contracts; executable roots construct
the dependencies used by services and workers.

The orchestrator has no repository mount, model key, GitHub token or harness.
A GitHub-only worker needs no model configuration. The original fixed demo
pipeline and its compatibility services have been removed.
`tests/fixtures/slug-project` is used only by the mock integration stack.

Use the [workflow and worker contract](docs/workflow-contract.md) for the current
configuration language and supported operations. Dated [designs, plans, and
verification notes](docs/superpowers/README.md) record earlier implementation
decisions and test runs; some describe behavior that has since changed.
The CLI's [`gh run view`](https://cli.github.com/manual/gh_run_view) and
[paginated API](https://cli.github.com/manual/gh_api) supply exact CI run data.

## API service database

`DATABASE_URL` configures PostgreSQL persistence for the API service. Event storage is
one consumer of the shared application database. The API owns the pool and service schema
compatibility check; feature repositories receive that pool. Run `migrate` with
the same `DATABASE_URL` before starting the API. Migrations remain immutable and
currently use PostgreSQL's `public` schema.

Development and CI Compose use `api-db`, database/owner `briquettes_api`,
and the `api-data` volume. `DATABASE_PASSWORD` sets the development password.
For Kubernetes, the service can consume the application URI generated by CNPG
for cluster `briquettes-api-cnpg`, with database/owner `briquettes_api`.
The API reads `API_TOKEN`; outgoing workers and clients read
`API_SERVICE_TOKEN`. Both names carry the same credential value. Compose maps
its single configured `API_TOKEN` value into the appropriate container variable;
workers do not receive database credentials.

`API_TOKEN` authenticates the service independently of the database. Without a
configured token the API serves public viewing, health/discovery and the dashboard,
while protected operations fail closed with 503 and event collection stays disabled.
`DATABASE_URL` is required for the API; all submitted executions have saved plans.
A configured service database is
always schema-checked; event collection starts only when both the pool and token exist.

See [events](docs/events.md) for feature-specific settings
and [storage ownership](docs/operations/storage-and-recovery.md) for recovery.

## Structured logs

API, orchestrator, and worker processes write JSON logs to stdout using
`log/slog`; Temporal SDK logs use the same logger. Container log scraping can
send these records to Loki.

Each HTTP request has its own `request_id`. Once known, validated `execution_id` and
`workflow` fields enrich downstream context-aware logs and the request completion
record. Execution IDs are assigned before configuration resolution. Activity logs
carry `execution_id`, `step_id`, `visit`, `worker_id`, `worker_revision`, and
`workflow_digest`, plus `activity_id`, `activity_type`, `temporal_run_id` and
`attempt` from Temporal. Activity failures preserve the original error for retry
classification. These scopes are rebuilt at process boundaries from explicit
execution/invocation data. Workflow code uses Temporal's replay-aware logger.

Process stdout/stderr reach their matching container streams independently of
event capture, including Claude. JSON log entries carry base64 bytes in at most
16 KiB input chunks, stream identity, byte offset and available execution/session
correlation. Codex, Claude, and mock originals, supplied context, final answers and
acceptance outcomes reach the API through authenticated HTTP. See [events](docs/events.md)
for storage, live queries, configuration, migrations and operational limits.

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
go vet ./...
docker compose config --quiet
```

The shared worker image includes Git, `gh`, Go, Node.js/npm, curl, and the Codex
and Claude CLIs. Deployment manifests can select an extended image when a worker
needs additional runtimes. Mount configuration read-only and supply a writable
private workspace PVC. API artifacts have their own volume; workers keep receipts
and the outbox inside their private workspace volumes. Workers create their directories themselves;
no init container is required. Native CLIs run noninteractively with fresh session
homes. Relative and dangling source symlinks are supported when their resolved
targets remain inside the source tree; escaping links are rejected.

GitHub Actions runs the [CI workflow](.github/workflows/ci.yml) on pull request
creation/updates/reopening and pushes to `main`, using the same self-hosted runner
scale set as Trollee. Pull requests that change only files under `docs/` complete
the `test` check after checkout and change detection, without running tests or
image builds. The workflow still reports a result so required checks do not stay
pending. Changes to `README.md` or any other path run the full pipeline; pushes
to `main` do too. Each PR update has its own concurrency group, so a newer push,
including a docs-only push, does not cancel running CI or replace queued work
from earlier updates. Main pushes retain their shared concurrency group.
After change detection, frontend checks, formatting/generated-contract checks
plus vet, Go tests, Go race checks, and integration tests run in parallel. The
`test` check collects all results and fails if any required branch fails or is
cancelled; image publication waits for that check. Go package execution remains
serialized within each test job because database-owning packages share a
Testcontainers reaper session.
`scripts/ci-go.sh` runs Go tests, race checks and vet in a
Go container beside the Docker daemon, with its Unix socket mounted for
Testcontainers, matching Trollee's backend tests. With no arguments it runs the
full suite; `test`, `race`, and `vet` select individual checks for CI. Formatting
and generation checks run on the Actions briquettes. The
[integration script](scripts/ci-integration.sh) builds the application and runs
mock recovery/replay beside the Docker daemon, so remote Docker needs no checkout
bind mounts or host port forwarding. Each run and Docker job owns separate images, volumes and
network resources; cleanup never prunes the shared daemon.

After tests pass, same-repository PRs publish the shared runtime image with
`dev-pr-<number>-<short-sha>` and `sha-<short-sha>` tags. Main publishes
`0.<run-number>.0`, `latest`, and `sha-<short-sha>`, matching homelab-images' tag
pattern. Fork PRs run tests and image-build validation without publishing.
The registry/image path and briquettes label are defined in the workflow.
Registry access follows Trollee's existing no-login setup; tests need no model,
GitHub, or registry credentials. Verbose build/integration output is printed only
on failure. Reproduce the integration job locally with
`TEST_NAMESPACE=local-check scripts/ci-integration.sh`.

### Upgrading contracts

Upgrade API, orchestrator, workers, CLI and workflow configuration together.
There are no compatibility aliases or replay/resumption guarantees for older
contracts. Migration 000006 clears incompatible API data; see [events](docs/events.md).

The workflow checks CI before review. Every successful review now pushes a new
commit, including approval without edits. Earlier checks describe the reviewed
input SHA, and do not certify the final review commit. Post-review CI remains a
separate workflow decision.

Dashboard Home Screen installation, icon regeneration, and the physical iPhone/iPad
verification checklist are documented in [internal/api/dashboard/README.md](internal/api/dashboard/README.md).
