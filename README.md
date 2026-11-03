# Briquettes

Give a coding task to an agent and follow it through implementation, pull request,
CI, and review. Workflows define the steps; the dashboard shows progress and
agent output.

![Briquettes dashboard](docs/images/dashboard.png)

## Run the demo locally

You need Docker with [Compose](https://docs.docker.com/compose/install/) 2.24.4
or newer, a compatible model service, and GitHub access to
[briquettes-demo](https://github.com/example-org/project-20).
The demo publishes a branch and PR, and waits for that repository's CI.

```sh
git clone https://github.com/ember-workbench/briquettes.git
cd briquettes
cp .env.example .env
```

### Set up the demo

The checked-in configuration uses example gateways. Before starting, choose the
services your agents will use:

1. **Briquettes configuration — `config/factory.yaml`:** set
   `model_providers.codex.url` to your model endpoint and choose supported models
   for `agents.implementer` and `agents.reviewer`. Keep `CODEX_API_KEY` as the
   provider's `api_key_env`. MCP tools are optional and disabled in the example.
2. **Container credentials — `.env`:** set `CODEX_API_KEY` and `GH_TOKEN`.
   The GitHub token needs repository contents, checks, commit statuses, and
   Actions read access, plus pull requests read/write access. Compose passes
   these credentials to the services that use them.
3. **Container Git access — `compose.yaml`:** the example routes GitHub Git
   traffic through `GIT_PROXY_BASE_URL`. Use a reachable proxy, or remove
   `GIT_CONFIG_COUNT`, `GIT_CONFIG_KEY_0`, and `GIT_CONFIG_VALUE_0` from the API
   and development services for direct access. An empty proxy URL keeps the
   example default. Supply Git credentials separately if your Git transport
   needs them; `GH_TOKEN` is passed only to the GitHub worker.

### Start Briquettes

```sh
docker compose up --build -d --wait
```

Open **<http://localhost:8000>**. No host Go or Node.js installation is needed.

### Submit a task

Select **briquettes-demo → New execution → software-change** and enter:

- **Working branch:** `docs/demo-quickstart`
- **Task title:** `Improve the equipment lending quickstart`
- **Task description:** `Make the README quickstart easier to follow. Verify its commands.`

Submit and follow progress in the dashboard. A successful run ends in
**approved**, with a PR in the demo repository. The workflow leaves merging to you.
Use a new working branch for a later task.

To stop while retaining data, run `docker compose down`. After changing config
or credentials, apply them with `docker compose up -d --force-recreate`.

## Where to go next

- [Use the CLI](docs/cli.md) to submit the same task from a terminal.
- [Configure workflows and agents](docs/workflow-contract.md) for your own work.
- [Understand the architecture](docs/how-it-works.md), process responsibilities and execution flow.
- [Operate Briquettes](docs/operations/storage-and-recovery.md): deployment, backups, and recovery.
- [Develop Briquettes](docs/development.md): tests and checks, including a mock stack
  that needs no model or GitHub credentials.
