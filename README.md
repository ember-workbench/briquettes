# Configurable software factory

A small Go application for serial, YAML-defined workflows on Temporal. HTTP and
A2A submit jobs; ordinary activities handle Git and GitHub CI; selected steps run
Codex or Claude with workflow-defined instructions.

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

The example [software-change workflow](tests/fixtures/slug-project/.midnight/workflows/software-change/workflow.yaml) runs:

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

The image bundles worker defaults in `config/workers/`. Each target repository
owns its workflow definitions, instructions, and documentation under
`.midnight/workflows/`:

```text
.midnight/workflows/software-change/
  workflow.yaml
  README.md
  IMPLEMENT.md
  REVIEW.md
```

The folder name selects the workflow, and `workflow.yaml` declares it. Keep its
instructions and documentation alongside the definition. The [test repository's
software-change workflow](tests/fixtures/slug-project/.midnight/workflows/software-change/)
is a complete working example. Homelab owns deployment settings; no workflow
catalog ConfigMaps or mounts are required.

## Run with real agents

Copy `.env.example` to `.env` if needed. The intended Codex gateway is
`https://service-01.example.invalid/llm/codex/v1`; the default Git rewrite points at
`https://service-01.example.invalid/git/`. Set `GIT_PROXY_BASE_URL` with a trailing
slash to change it. Submitted and persisted repository URLs remain canonical
GitHub HTTPS URLs.

Supply `GH_TOKEN` only to the GitHub worker with contents, checks, commit statuses,
and Actions read access, plus pull requests read/write access. The configured
PR operation opens or reuses a PR before CI inspection. The target repository
must trigger checks on PR creation/updates or candidate branch pushes; the
application does not dispatch workflows or reruns.

```sh
docker compose up --build -d --wait
docker compose run --rm client \
  --workflow software-change \
  --repository https://github.com/OWNER/REPOSITORY.git \
  --base-branch main \
  --branch feature/requested-change \
  --issue-url https://trollee.example/issues/123 --wait \
  'Implement the requested change'
```

Use `--a2a` for A2A submission. The software-change example requires `--branch`;
other workflows follow their declared input requirements and defaults.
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

Submission, cancellation, worker ingestion/uploads and `/api/a2a` require
`Authorization: Bearer <API_SERVICE_TOKEN>`. Repository/job lists, job status,
history, events/SSE, original source records and artifact downloads are public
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
curl -fsS -H "Authorization: Bearer $API_SERVICE_TOKEN" http://localhost:8000/api/jobs -H 'Content-Type: application/json' -d '{
  "job_id": "change-1",
  "workflow": "software-change",
  "inputs": {
    "repository": "https://github.com/OWNER/REPOSITORY.git",
    "base_branch": "main",
    "working_branch": "feature/requested-change",
    "task": "Implement the requested change",
    "issue_url": "https://trollee.example/issues/123"
  }
}'
curl -fsS -H "Authorization: Bearer $API_SERVICE_TOKEN" http://localhost:8000/api/jobs/change-1
curl -fsS -H "Authorization: Bearer $API_SERVICE_TOKEN" -X POST http://localhost:8000/api/jobs/change-1/cancel
```

Submission returns 202 after Temporal accepts it. Status exposes
`execution_progress` while running and `execution_result` after completion.
A completed workflow can end in `changes_requested`; exhausted operational retries
fail the execution. Each history entry contains its typed exported results.
Artifacts download through `/api/jobs/<job_id>/artifacts/<artifact_id>`.

Reusing a job ID addresses the first accepted execution, even if the new body
differs. Temporal's history retention bounds this deduplication window.

The A2A agent card is at `/.well-known/agent-card.json`. A2A 0.3 supports
`message/send`, `tasks/get`, and `tasks/cancel`, asynchronously. Supply
`metadata.factory.workflow` and `metadata.factory.inputs` in `message/send`.
Inputs are explicit in both transports; message text does not populate `task`.
Reusing a `messageId` produces the same job ID. Result metadata contains the same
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
response, err := client.GetJob(ctx, "change-1")
if err != nil {
    return err
}
defer response.Body.Close()
// Check response.StatusCode before decoding into factoryapi.JobStatus.
```

The raw client operations return an HTTP response whose body the caller owns.
For artifacts, use `DownloadArtifact`, check the status, stream `response.Body`
to its destination with `io.Copy`, and close it on every path. Convenience
`WithResponses` methods buffer bodies, so prefer raw operations for downloads or
when applying response-size limits. This contract covers the existing job API;
execution-history reads are public; ingestion still requires the service credential.

The REST API and A2A transport use `/api/*`; configure clients and workers with
an origin/base URL such as `http://localhost:8000`, without appending `/api`.
Generated clients add the route prefix. Regenerate/update external clients and
roll the API and worker images together when adopting this route change.
`/.well-known/agent-card.json` stays at its standard discovery path and advertises
`/api/a2a`. `/health` remains a compatibility alias for deployed health probes;
new probes should use `/api/health`. Other former unprefixed API paths are removed.

## Dashboard

Open <http://localhost:8000/> after starting the stack. `/api/service-info` returns
the JSON service endpoints; `/dashboard` remains a compatible page alias. Select a recorded
repository and a run to replay its saved agent events and follow new ones over
SSE. Desktop navigation and output scroll independently. Scrolling up pauses
following; **Jump to latest** resumes it. The displayed window retains 2,000
events and explicitly labels omitted earlier entries. **Jump to top** scrolls to
the first retained entry and pauses following without reloading output.

The workflow timeline shows observed steps/visits and activity attempts, including
repeated visits. It does not draw future configured steps. Expand an execution to
inspect activity state and timestamped pending snapshots. Live status and stored
history refresh every five seconds while visible. Collection, processing and
capture warnings remain visible when evidence is incomplete.

Codex messages, command results, file changes and tool events appear when the
provider publishes them; this is not a raw interactive terminal or guaranteed
token-by-token text. Claude live event capture is deferred. The dashboard has no
write controls or embedded credential. Keep `DATABASE_URL` and `API_TOKEN`
configured on the service so history collection starts, and keep workers' service
credentials configured for publication. Load more controls indicate partial
repository/run lists; running jobs are ordered first within the loaded runs.

## Configuration and responsibility boundaries

The request root contains `job_id`, `workflow`, and `inputs`. The selected
workflow declares accepted inputs, their types, requirements, and defaults;
unknown inputs are rejected. The software-change example requires `repository`,
`base_branch`, `working_branch`, and `task`. It explicitly binds those values
through `inputs.*`. The working branch has no generated default, and the PR
targets the supplied base branch.

The current repository workflow loader also needs `inputs.repository` and
`inputs.base_branch` to locate `.midnight/workflows/<workflow>/workflow.yaml`, including for
report-only submissions. That lookup happens before loading the YAML. The YAML's
`name` must match the request. Missing branches/files and invalid definitions
reject submission; there is no bundled fallback or default workflow.
`request.workflow` remains available as execution context.

The API freezes the workflow, source commit/path, request context, normalized
inputs, and selected worker metadata in Temporal. Branch changes affect later
submissions. The source commit pins the workflow configuration; subsequent worker
checkouts retain their existing branch/candidate semantics. Fetching is bounded
to 30 seconds and workflow YAML to 256 KiB.

Workers load their own handler capabilities, queues, revisions, and workspace
owners from `WORKER_DIR` (default `config/workers`), selected by `WORKER_ID`.
The API loads the same deployment-owned descriptors to validate and route steps.
Neither service loads a workflow catalog at startup. Defaults ship in the image;
restart API and workers after changing descriptors. Repository workflows bind
`inputs.working_branch`; commit and push are automatic agent completion activities.
Unknown operations, invalid
owners, and shared queues prevent startup. Workflows reference workers by ID but
do not declare deployment routing or grant capabilities. Existing revision guards
remain; workflow/worker version negotiation is deferred.

Workflows define operations and coordination. Deployments supply private model
configuration, credentials, tools, and storage; workflow YAML contains no permission
allowlists. The GitHub worker runs PR and CI operations directly without an agent
harness. Agent workers run the typed implementation, review, and report modes,
whose schemas and result validation remain application contracts.
`AGENT_NATIVE_CONFIG_DIR` supplies selected native settings; `AGENT_PASS_ENV`
explicitly permits extra variables in agent processes. Settings are copied into a
fresh session home for every invocation; conversation histories are never copied.

Agent steps can load an ordered list of project instruction files under `with`.
For example, implementation can use:

```yaml
instruction_files:
  value: [IMPLEMENT.md]
```

Review can instead list `[REVIEW.md]`. Paths are relative to the selected workflow's
folder beside `workflow.yaml`. For `software-change`, `IMPLEMENT.md` loads
`.midnight/workflows/software-change/IMPLEMENT.md`, and `REVIEW.md` loads
`.midnight/workflows/software-change/REVIEW.md`. Arbitrary filenames and subdirectories
inside that workflow folder are supported. Files are selected explicitly; a `README.md`
is only included in the prompt when listed in `instruction_files`.

The orchestrator resolves these paths before sending the activity request. The worker
reads the files from its checkout and puts their contents into the prompt, in list
order after the fixed execution protocol. Review reads from the exact candidate
checkout. Optional inline `instructions` can add step-specific guidance after the
project files. Omitting both leaves the execution protocol and task context.
Configured files must exist, remain inside the selected workflow folder (including
symlink targets), and contain UTF-8 text with at most 64 KiB of combined contents.
The workflow folder itself must be a real directory.
A file error prevents agent invocation. Each fresh attempt rereads the retained
files; recovering an accepted implementation answer or a completion receipt does
not invoke the agent again.

The example `software-change` workflow declares `IMPLEMENT.md` for implementation
and `REVIEW.md` for review, so its target repository must contain those files beside
`.midnight/workflows/software-change/workflow.yaml`. Custom workflows can omit
`instruction_files` when project files are not needed. The example supplies
no default inline instructions.

A workspace is identified by `(job_id, owner_id, step_id, visit)`. Its path is
`WORKSPACE_ROOT/jobs/<job>/<owner>/visits/<hash>/workspace`, where `<hash>` is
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

Implementation and review agents propose a structured summary and commit message.
Review also returns its approval decision and feedback, and may edit the candidate.
After the agent answer is durably accepted, the orchestrator always schedules
mechanical commit and push activities on that worker, each with its own retry
boundary. Neither operation invokes AI; a commit/push failure does not rerun the
agent. Workflow YAML cannot configure, omit, or reorder those completion activities.
Report-only agents do not commit or push. A no-change completion reuses HEAD.
The completed step exports `candidate`, `commit_message`, and `working_branch`
alongside the agent's summary and review feedback. The candidate carries the exact
commit SHA for checks. Commit verifies a clean worktree, while ignored build
products may remain. No full-worktree archive or Git bundle is created.

Branch checkouts use a depth-one, single-branch clone without tags. Exact-candidate
checkouts start at depth two and increase the bounded fetch depth only as needed
to prove baseline ancestry, up to 4096 commits; they fail if that proof cannot be
established within the limit. The workflow definition fetch is also depth one.

Accepted answers and prepared commit intents live beside the visit workspace
on its PVC. After an agent interruption, a fresh session sees partial edits. After
an answer is accepted, retries skip the agent and recover the prepared commit. Its
SHA is recorded and pinned in the existing Git object database before the branch
moves; a retry recognizes the same commit after a lost reply. Unexpected edits or
branch movement fail without overwriting work. `github.pr.create` reconciles an
existing matching open PR before creating one and exports its URL. A retry after
a lost response reuses the created PR. Closed, ambiguous, or mismatched PRs fail
explicitly. Its placement is controlled by workflow YAML.

| Entry point / package | Responsibility |
| --- | --- |
| `cmd/api`, `internal/api` | HTTP/A2A translation, repository workflow loading, submission/status/cancel |
| `cmd/orchestrator`, `internal/orchestrator` | Serial routes, visit limits, retries and polling timers |
| `cmd/worker` | Compose only advertised typed activities and private worker dependencies |
| `internal/execution` | Shared invocation identity, execution progress, and step/result history |
| `internal/definition` | Workflow/worker models, strict YAML, graph/binding validation, policy, input resolution and frozen snapshots |
| `internal/operations` | Operation declarations, execution kinds, bindings and activity/complete result contracts |
| `internal/agent` | Agent messages, prompt context, instruction validation, harness invocation and accepted answers |
| `internal/harness` | Native coding CLI adapters and fresh session setup |
| `internal/gitops` | Git messages and validation, checkout preparation, verification, commit/push recovery, activity adapters |
| `internal/repositoryworkflow` | Temporary workflow fetch and immutable configuration source |
| `internal/githubpr`, `internal/githubci` | Domain messages, PR reconciliation and exact-commit check/status inspection |
| `internal/workspace` | Visit identity, directory addressing and exclusive leases |
| `internal/artifact` | Immutable outputs and invocation receipts |
| `internal/process` | Subprocess-group lifetime shared by Git, workflow fetching and harnesses |

Within `gitops`, start at [activity.go](internal/gitops/activity.go) for leases,
receipts and Temporal errors, [client.go](internal/gitops/client.go) for the Git
implementation dependency, and [state.go](internal/gitops/state.go) for recovery
records. Checkout copying is private to Git preparation in
[copy.go](internal/gitops/copy.go); it replaces partial destination entries
without following their symlinks.

Messages live with the operation they describe: `gitops.CommitResult`,
`githubci.CheckReport`, and `agent.ImplementationInput`. Workspace and artifact
references are `workspace.ID` and `artifact.Ref`. Activity names, validation,
and domain limits have the same owners. The orchestrator uses those messages
to schedule work; Git commands and external calls still run only in activities.
API requests and responses live in `api`; configuration models and policies live
in `definition`. `operations` owns bindings and operation/result declarations.
There is no generic contracts package.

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

`DATABASE_URL` configures PostgreSQL persistence for the API service. History is
one consumer, not a separate database. The API owns the pool and service schema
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
while protected operations fail closed with 503 and history stays disabled.
Without `DATABASE_URL`, stateless job and artifact operations remain available.
A configured service database is
always schema-checked; history starts only when both the pool and token exist.

See [execution history](docs/execution-history.md) for feature-specific settings
and [storage ownership](docs/operations/storage-and-recovery.md) for recovery.

## Structured logs

API, orchestrator, and worker processes write JSON logs to stdout using
`log/slog`; Temporal SDK logs use the same logger. Container log scraping can
send these records to Loki.

Each HTTP request has its own `request_id`. Once known, validated `job_id` and
`workflow` fields enrich downstream context-aware logs and the request completion
record. Job IDs are assigned before repository workflow loading. Activity logs
carry `job_id`, `step_id`, `visit`, `worker_id`, `worker_revision`, and
`workflow_digest`, plus `activity_id`, `activity_type`, `scheduler_run_id` and
`attempt` from Temporal. Activity failures preserve the original error for retry
classification. These scopes are rebuilt at process boundaries from explicit
job/invocation data. Workflow code uses Temporal's replay-aware logger.

Process stdout/stderr reach their matching container streams independently of
history capture, including Claude. JSON log entries carry base64 bytes in at most
16 KiB input chunks, stream identity, byte offset and available job/session
correlation. Codex and mock originals, supplied context, final answers and
acceptance outcomes reach the API through authenticated HTTP. See [execution history](docs/execution-history.md)
for storage, live queries, configuration, migrations and operational limits.

## Verify

```sh
go test ./...
go test -race ./internal/... ./pkg/... ./cmd/...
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
scale set as Trollee. `scripts/ci-go.sh` runs Go tests, race checks and vet in a
Go container beside the Docker daemon, with its Unix socket mounted for
Testcontainers, matching Trollee's backend tests. Formatting and generation checks
run on the Actions briquettes. The
[integration script](scripts/ci-integration.sh) builds the application and runs
mock recovery/replay beside the Docker daemon, so remote Docker needs no checkout
bind mounts or host port forwarding. Each run owns separate images, volumes and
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
