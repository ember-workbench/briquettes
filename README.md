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
| Install the CLI and connect to an API | [CLI](#cli) |
| Run the server locally | [Local setup](#run-locally-with-docker-compose) |
| Understand the processes and execution lifecycle | [How it works](docs/how-it-works.md) |
| Configure workflows, agents, workers or API clients | [Workflow and API contract](docs/workflow-contract.md) |
| Understand dashboard state, events and live output | [Execution events](docs/events.md) |
| Deploy workers, recover state or validate backups | [Storage and recovery](docs/operations/storage-and-recovery.md) |
| Run checks or understand CI | [Development](docs/development.md) |

## CLI

`briquettes` and its short name `mr` are standalone clients for a running
Briquettes API. Use them directly in a terminal, in scripts, or through a
coding agent. Both names provide the same commands. Installation and API access
require no Docker or local server checkout.

### Install

This repository is private, so GitHub installations need authenticated Git
access. Existing Git credentials work; with GitHub CLI, use `gh auth login` and
`gh auth setup-git` to configure HTTPS access.

For Go installation and direct `go run` commands, also mark this module private
so Go bypasses the public module proxy and checksum database:

```sh
export GOPRIVATE="${GOPRIVATE:+${GOPRIVATE},}github.com/ember-workbench/briquettes"
```

Keep that setting in your shell configuration for future sessions. See
[Go's private-module documentation](https://go.dev/ref/mod#private-modules).

With Homebrew, use this repository as a tap and install the main-branch build:

```sh
brew tap ember-workbench/briquettes https://github.com/ember-workbench/briquettes
brew install --HEAD ember-workbench/briquettes/briquettes
```

This installs both command names and their man pages. To update the main-branch
build, run `brew upgrade --fetch-HEAD ember-workbench/briquettes/briquettes`.
The checked-in formula currently builds from main (`--HEAD`); it does not provide
versioned release bottles. See [Homebrew's tap documentation](https://docs.brew.sh/Taps.html).

With Go 1.27.1 or newer, install from GitHub:

```sh
go install github.com/ember-workbench/briquettes/cmd/briquettes@latest
go install github.com/ember-workbench/briquettes/cmd/mr@latest
```

Or, from a checkout containing this CLI:

```sh
go install ./cmd/briquettes ./cmd/mr
```

Go installs binaries into `GOBIN`, or `$(go env GOPATH)/bin` when `GOBIN` is
unset. Put that directory on your `PATH`. Use `@v0.<build>.0` instead of `@latest`
to select a published release. Main image publications create the matching Git
tag; `mr version` reports the release and source revision. Checkout builds report
`devel` plus available Git metadata unless release metadata is injected.

### Test a PR or select a specific revision

Go can run a CLI directly from a GitHub commit without replacing your installed
binary. Use the PR's full head commit SHA, not its number or browser URL:

```sh
go run github.com/ember-workbench/briquettes/cmd/mr@COMMIT_SHA --help
go run github.com/ember-workbench/briquettes/cmd/mr@COMMIT_SHA execution list
```

Branch names and release tags also work in place of `COMMIT_SHA`; use an exact
SHA or release tag for repeatability. The revision must contain `cmd/mr`. For a
fork, the simplest route is to check out that fork and run `go run ./cmd/mr …`.
Go caches downloads and builds. The same profile config is used with either
installation method. Replace `go run` with `go install` to replace the installed
Go binary; ensure your `PATH` selects the intended Go or Homebrew installation.

PR images are tagged `dev-pr-<number>-<sha>` and `sha-<sha>`. Successful PR
publication creates the matching `dev-pr-<number>-<sha>` Git tag, which Go can
use in place of a commit SHA. Go may report a pseudo-version for these
non-semantic PR tags. Main releases create matching `v0.<build>.0` source and
image tags.

### Connect to the API

```sh
mr profile set --url https://briquettes.example.com
mr repository list
mr version
```

This saves the `default` profile. With no configuration it points to
`http://localhost:8000`. Add named connections and choose the active one:

```sh
mr profile set --profile lab --url https://briquettes.example.com --token-env MR_LAB_TOKEN
export MR_LAB_TOKEN=your-service-token
mr profile use --profile lab
mr execution list
mr execution list --profile default
mr profile list
```

Profiles store URLs and token environment-variable names, never token values.
Without `--token-env`, the token is read from `API_SERVICE_TOKEN`. This is the
bearer credential configured as `API_TOKEN` on the server. REST reads and
execution starts are public; cancellation and all A2A operations require it.
The CLI refuses redirects and never forwards the credential to another origin.

Configuration is stored at `~/.config/briquettes/config.json` on macOS
and Linux. An absolute `XDG_CONFIG_HOME` overrides `~/.config`. Windows uses its
OS user config directory. `mr profile list` shows the exact path;
set `MR_CONFIG` to override it. The file is written with owner-only permissions.
`mr profile get` reads the active profile; `--profile NAME` reads a selected one.

Connection selection follows these rules:

- Profile: `--profile`, then `MR_PROFILE`, then the persisted active profile
  (initially `default`).
- URL: `--url`, then `API_SERVICE_URL`, then the selected profile's URL, then
  `http://localhost:8000`.
- Token: the environment variable named by the selected profile's `token_env`,
  defaulting to `API_SERVICE_TOKEN`.

Set URLs without `/api`; the generated client adds the routes. Deployment path
prefixes are supported. Flags follow the command, for example
`mr execution list --url https://briquettes.example.com`. Host environment variables
are read directly.

`mr version` shows two lines: the client release/revision and the running server
release/revision, including the server's independent OpenAPI contract version.
It uses the same connection/profile as other commands. If the server is
unreachable, the client line still appears, the server is marked unavailable,
and the command exits with an error.

### Discover workflows and start an execution

```sh
mr repository list
mr workflow list --repository homelab
mr workflow get --repository homelab --workflow maintenance
```

`workflow get` returns the actual workflow input names, types, descriptions,
required fields and defaults. Add `--json` for machine-readable output. Those declarations drive validation before
an execution is started; the server validates again against its current
configuration. The CLI assumes no task-specific inputs. Repository URL and base
branch are owned by server configuration.

Supply the declared inputs with repeated `--input name=value` flags or a JSON
file containing an object of strings:

```sh
mr execution start --repository homelab --workflow maintenance \
  --inputs-file inputs.json
```

For example, **if the selected workflow declares `question`**, supply it with
`--input 'question=Why is this check failing?'`. Values may contain equals signs
and multiline text. `--inputs-file -` reads JSON from stdin. Duplicate keys are
rejected, including keys supplied in both a file and a flag. Declared defaults
are applied; unknown, missing required, blank required, oversized and invalid
input values are rejected.

Add `--id change-142` to use a stable execution ID when retrying an uncertain
start. Add `--wait` to wait for its terminal state, or wait later:

```sh
mr execution get --id EXECUTION
mr execution wait --id EXECUTION --timeout 30m
mr execution cancel --id EXECUTION
```

Stopping a wait never cancels the execution. Cancellation is a separate request,
and acceptance does not mean cancellation has finished.

### Inspect executions and stream session output

```sh
mr execution list --repository homelab --status running --limit 20
mr execution detail --id EXECUTION
mr execution events --id EXECUTION --session-id SESSION --limit 20
mr execution stream --id EXECUTION --session-id SESSION
```

`detail` exposes recorded step visits, attempts and sessions. Events and streaming
accept `--session-id`, `--attempt-id`, `--source`, `--type`, and `--include-raw`.
Raw diagnostic payloads are omitted by default. List/event commands return one
page; use the response's `next_cursor` as `--cursor` to continue.

Streaming displays the REST SSE feed as readable events. Use `--json` for one
JSON frame per line or `--raw` for the unmodified SSE feed: `execution-state` frames carry
execution-wide snapshots and `agent-output` frames carry recorded output. Only
output frames have resumable `id` values. Reconnect manually with
`--cursor LAST_OUTPUT_ID` to resume strictly after the last output. The stream
stays open until interrupted or disconnected, including after completion; a
disconnection returns an error. This follows recorded output rather than
attaching an interactive terminal to an agent.

### A2A

`--a2a` selects the existing A2A transport for `execution start`, `get`, `wait`,
and `cancel`. Workflow discovery uses REST with either transport:

```sh
mr execution start --repository homelab --workflow maintenance \
  --inputs-file inputs.json --a2a --wait
mr execution get --id EXECUTION --a2a
```

The service does not support A2A streaming. `execution stream` uses REST SSE,
including for executions started through A2A.

### Help and automation

```sh
mr --help
mr execution start --help
mr help execution stream
mr version
mr help --man > briquettes.1
man ./briquettes.1
```

A [generated man page](docs/briquettes.1) is also checked in. Command help
reuses the generated SDK's embedded OpenAPI operation descriptions, query
parameter types, constraints and defaults. Workflow input help is discovered
from the live API through `workflow get`.

Commands print readable tables and text by default. Add `--json` to resource
commands for machine-readable output on stdout. Version prints two readable
lines. Start prints acceptance; `--wait` also prints final status. Progress and
diagnostics go to stderr. Streaming defaults to readable events; `--json` emits
one JSON frame per line and `--raw` preserves the SSE feed. Exit code `0` means the command succeeded or the waited execution
completed, regardless of its workflow business outcome. Exit code `1` means a
command/API error or a waited execution failed, was canceled, timed out, or was
terminated. An interrupt or wait timeout leaves execution state unchanged.

The former `submit` executable and its task-specific flags have been replaced
by `mr execution start` with workflow-defined inputs.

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

## Start an execution

In the dashboard, select a repository and **New execution**. The form follows
that workflow's declared inputs. For terminal, script, or agent use, see the
[standalone CLI](#cli).

For direct integrations, see the [workflow and API contract](docs/workflow-contract.md)
and [OpenAPI specification](api/openapi.yaml). They cover REST/A2A wire formats,
authentication, execution identity, and generated Go clients.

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
