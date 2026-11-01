# Briquettes

A small Go application for serial, YAML-defined workflows on Temporal. HTTP and
A2A submit executions; ordinary activities handle Git and GitHub CI; selected
steps run Codex or Claude with workflow-defined instructions.

![Briquettes dashboard showing executions and recorded agent output](docs/images/dashboard.png)

<details>
<summary>Create a workflow execution</summary>

![New workflow execution dialog with workflow selection, task instructions, and a working branch](docs/images/new-workflow-run.png)

</details>

## Start here

| I want to… | Read |
| --- | --- |
| Run locally and submit work | This README |
| Understand the processes and execution lifecycle | [How it works](docs/how-it-works.md) |
| Configure workflows, agents, workers or API clients | [Workflow and API contract](docs/workflow-contract.md) |
| Understand dashboard state, events and live output | [Execution events](docs/events.md) |
| Deploy workers, recover state or validate backups | [Storage and recovery](docs/operations/storage-and-recovery.md) |
| Run checks or understand CI | [Development](docs/development.md) |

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
[Configure connections](#configure-connections) below, or
run the [Docker integration checks](#run-checks-with-docker) to exercise the
workflow without model or GitHub calls.

Stop the stack while keeping its database, artifacts, and worker workspaces:

```sh
docker compose down
```

## How execution works

A **workflow** defines a serial graph of steps. A **plan** records submitted
intent; an **execution** runs a frozen copy of the resolved configuration and
inputs. Configuration changes affect new submissions. Plan editing and plan
navigation are future work.

The example [software-change workflow](config/workflow-templates/software-change.yaml)
uses explicit preparation, agent, Git, PR and CI steps:

```text
prepare → implement → commit → push → PR → CI → review → approved
              ↑                           │       │
              └──────── feedback ──────────┴───────┘
```

Agent steps leave changes uncommitted. The graph chooses publication and checks,
including anything after review. CI inspects the exact candidate SHA; absent or
unfinished checks remain pending, and expected checks GitHub has not reported
cannot be detected.

Implementer and reviewer share files but retain separate conversations. Per-step
Temporal sessions reserve workers; a workspace manager saves and restores state
between steps. Retries, polling, revision visits and worker-loss recovery have
different limits; see [how it works](docs/how-it-works.md#retry-and-workspace-lifecycle).

## Configure connections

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

The API loads [config/factory.yaml](config/factory.yaml) and the
[workflow templates](config/workflow-templates/) at startup. Workers load the
factory file and select their configured `WORKER_ID`. Restart services after
configuration changes. Target repositories need no Briquettes workflow or prompt files.
See the [configuration contract](docs/workflow-contract.md) for named harnesses,
agents, instructions and overrides, and [worker deployment](docs/operations/storage-and-recovery.md#deployment-and-upgrades)
for SSH helpers, manager storage and Kubernetes setup.

All services use `TEMPORAL_ADDRESS` and `TEMPORAL_NAMESPACE`. The application
defaults to namespace `briquettes`; provision it before starting services.
Compose explicitly uses the development server's existing `default` namespace.
Keep every client, including replay tools, on the same namespace.

## Submit work

In the dashboard, select a repository and **New execution**. The form follows
the selected workflow's declared inputs. Use the CLI for scripted submissions:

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

### HTTP and A2A

REST submission and public GET/HEAD reads require no authentication. Anyone who
can reach these reads can inspect prompts, output and artifacts. Cancellation,
worker ingestion/uploads and A2A require a bearer service token. The API reads
`API_TOKEN`; workers and clients read the same value as `API_SERVICE_TOKEN`.
Without a configured API token, protected operations return 503 and event
collection is disabled. Wrong or missing credentials return 401 when a token is
configured.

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
curl -fsS http://localhost:8000/api/executions/change-1
curl -fsS -H "Authorization: Bearer $API_SERVICE_TOKEN" -X POST http://localhost:8000/api/executions/change-1/cancel
```

Submission returns 202 with `execution_id`, `plan_id` and `status_url` after
Temporal accepts it. Reusing a saved execution ID recovers the original plan and
frozen inputs even if the new body differs. Retry an uncertain start with the
same ID; saved-but-not-started work is not dispatched automatically on restart.
An ID retained by Temporal for a different plan returns 409 and requires a new ID.

The A2A agent card is at `/.well-known/agent-card.json`, advertising `/api/a2a`.
A2A 0.3 supports asynchronous `message/send`, `tasks/get` and `tasks/cancel`.
Set `metadata.factory.repository`, `metadata.factory.workflow` and
`metadata.factory.inputs`; message text does not populate `task_title`.
Reusing a `messageId` produces the same execution ID. Result metadata contains
the same factory status as HTTP.

Use `API_SERVICE_URL` as the client base URL (`submit --url` overrides it),
without appending `/api`. The API uses `PUBLIC_URL` for advertised links.
The CLI binds its token to the configured origin and refuses redirects.
See [REST API and Go client](docs/workflow-contract.md#rest-api-and-go-client)
for generated clients, response ownership and route compatibility.

## Run checks

From the repository root, with Go 1.27.1 and Docker available:

```sh
scripts/ci-go.sh
scripts/ci-integration.sh
```

These are the same scripts CI uses: the first runs vet, Go tests and race checks;
the second builds an isolated stack and verifies integration, recovery and
Temporal replay. Go checks run directly on the host, with Testcontainers using
Docker for database tests. The integration script runs its stack and tests in
Docker and cleans up its own resources. See [development](docs/development.md)
for individual checks, quality checks and resource settings.
