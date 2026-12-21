# Briquettes

Briquettes is an Agentic Software Factory. It coordinates specialist work
on a repository through a Foreman and a shared work item. The web workspace lets
users start work, read conversations, and monitor progress.

## Requirements

- A kagent gateway compatible with the client version in [go.mod](go.mod).
- A PostgreSQL database accessible to all Briquettes replicas. CI uses PostgreSQL 17.
- A GitHub App for browser authentication and repository discovery.
- Agent resources and tool bindings. See the [Helm chart](charts/briquettes/README.md).

For local development requirements, see [Contributing](CONTRIBUTING.md).

## Deploy with Helm

Use the [Helm chart](charts/briquettes/README.md) to configure Briquettes, the
Agents, worker pools, and sandbox templates. Supply model and provider settings,
credential references, and network grants.
The [Flux example](examples/flux/briquettes.yaml) shows a sample deployment.

## Run

Before you start Briquettes, complete these steps.

1. Set up the GitHub App and kagent authentication. See the
   [chart guide](charts/briquettes/README.md#authentication).
2. Configure the default sandbox template in [config/briquettes.yaml](config/briquettes.yaml).
3. Supply the GitHub installation token file and sandbox image. See
   [Git authentication](charts/briquettes/README.md#git-authentication).
4. Copy the example environment file if `.env` does not exist.

   ```sh
   cp .env.example .env
   ```

5. Edit `.env` with the connection and authentication settings. Use a separate
   HTTPS origin for callbacks and MCP. The browser also needs an HTTPS origin.
   See [.env.example](.env.example) for the available settings.

The API needs an Agent catalogue to create work items. The separate controller
runs in Kubernetes and populates the catalogue in PostgreSQL. Use a database
that the controller populates for the same namespace. The controller requires
a separate Kubernetes deployment. See [catalogue configuration](docs/operations/storage-and-recovery.md#agent-catalogue).

### With Docker Compose

Start Briquettes and its local PostgreSQL database.

```sh
docker compose up --build
```

Compose runs the database migrations before it starts Briquettes. It uses the default
namespace `briquettes`. Provide HTTPS routes to both Briquettes listeners.
A fresh Compose database has an empty catalogue. To create work items, the
controller must populate that database. Open Teams to create an Agent team.
Open Repositories to assign the team to a repository discovered by Briquettes.

### From source

Make sure that the PostgreSQL database is available.

1. Build the web workspace.

   ```sh
   npm --prefix web ci
   npm --prefix web run build
   ```

2. Set `BRIQUETTES_NAMESPACE` in `.env` if the controller uses a namespace other
   than `briquettes`.
3. Load the environment settings.

   ```sh
   set -a
   . ./.env
   set +a
   ```

4. Run the migrations.

   ```sh
   go run ./cmd/api migrate
   ```

5. Start Briquettes.

   ```sh
   go run ./cmd/api
   ```

## Web workspace

1. Open the URL in `BRIQUETTES_BROWSER_ORIGIN`.
2. Sign in with GitHub.
3. Select **New work item**.
4. Select a repository. Enter a title and description.
5. Select **Create work item**.

Briquettes creates the assigned Foreman conversation. The workspace sends the
work item description as the first message. Open linked expert conversations
to inspect their work. Use the work item view to monitor progress or cancel the
work item.

## Documentation

- [Contributing](CONTRIBUTING.md) — engineering rules, local builds, and tests.
- [How Briquettes works](docs/how-it-works.md) — architecture and responsibilities.
- [Work item and tool contracts](docs/workflow-contract.md) — application behavior and client APIs.
- [Response notifications and sandbox outcomes](docs/events.md) — notices and event streams.
- [Storage and recovery](docs/operations/storage-and-recovery.md) — persistence and operations.
- [OpenAPI](api/openapi.yaml) — REST interface definitions.
- [Helm chart](charts/briquettes/README.md) — deployment and configuration.
- [Skills](skills/README.md) — skill selection and packaging.
