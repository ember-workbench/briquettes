# Briquettes

A small backend for foreman-led work. Submit a work item, let a kagent foreman delegate to a researcher, attach the structured report, and let the foreman explicitly complete the item. Temporal owns the durable state. One Go process serves HTTP and runs the Temporal worker.

This branch replaces the previous deterministic workflow engine. It has no frontend, workflow YAML, local coding harnesses, workspaces, transfers, or application database.

## Run

Requires Go **1.27.3**, a Temporal service with the configured namespace, and a kagent **v1.0.0** gateway reachable over HTTP/2 gRPC and HTTP Agent Card discovery.

```sh
cp .env.example .env
# Edit .env for your deployment, then export its settings:
set -a
. ./.env
set +a
go run ./cmd/api
```

`TEMPORAL_ADDRESS` defaults to `localhost:7233`; `TEMPORAL_NAMESPACE` defaults to `briquettes`. For a disposable local Temporal service, install [Temporal CLI](https://github.com/temporalio/cli/releases/tag/v1.10.0) and run:

```sh
temporal server start-dev --namespace briquettes
```

Alternatively `docker compose up --build` starts Briquettes and a persistent development Temporal server. Set `KAGENT_URL` and `BRIQUETTES_CALLBACK_URL` in `.env` first. Inside containers, `localhost` refers to that container: use reachable service routes or `service-07.example.invalid` for a host gateway. The callback URL must resolve to Briquettes **from kagent**. Compose's Temporal setup is for development, not production.

## Container image

After checks pass on a push to `main`, CI creates Git tag `v0.<CI-run-number>.0` and publishes `ghcr.io/ember-workbench/briquettes` for `linux/amd64` with that version, the version without `v`, `sha-<full-commit-sha>`, and `latest`. PRs run verification without building or publishing a container image. Pin a version, digest, or SHA tag for deployments.

Run this image behind an internal Kubernetes Service, mount your `config/briquettes.yaml`, and provide `KAGENT_URL`, `BRIQUETTES_CALLBACK_URL`, `TEMPORAL_ADDRESS`, and `TEMPORAL_NAMESPACE`. Point callbacks at that Service or its ingress. Deployment and agent manifests belong in the homelab repository.

## External agents

Agent manifests belong in the **homelab repository**, deployed in namespace `briquettes`. This repository only binds logical agent names in [config/briquettes.yaml](config/briquettes.yaml). Its example repository URL is frozen into each submitted item with base branch `main`.

The homelab deployment must supply:

- A foreman capable of returning one JSON decision per turn: `delegate` with an allowed agent and instructions, or `complete` with a final summary. Briquettes supplies these instructions in the initial prompt. See the [application result contracts](docs/workflow-contract.md#agent-result-contracts). No Briquettes MCP binding is needed.
- A `researcher` that summarizes supplied text. Briquettes's assignment prompt requests `{"summary":"..."}`. Neither agent requires a kagent template output schema or a particular harness; Briquettes validates both result contracts with JSON Schema.
- Agent Cards advertising push notifications, a gateway supporting immediate-return sends and persisted task reads, and network access from kagent to Briquettes's callback routes.

For callback URLs using HTTP or internal/loopback addresses, the external kagent Helm deployment must explicitly allow the selected destination:

```yaml
config:
  push:
    allowHttp: true             # Required only for http:// callback URLs.
    allowPrivateNetworks: true  # Required for private/loopback destination IPs.
```

Both default to false in [kagent v1.0.0](https://github.com/kagent-dev/kagent/blob/v1.0.0/helm/kagent/values.yaml). Use these settings only for the intended trusted development deployment. Network reachability alone is insufficient. Briquettes does not change this external configuration.

The foreman receives the current item and allowed agents' card descriptions once on its initial turn. Later turns receive the latest item, including results, in the same session. It needs no kagent-specific knowledge. Neither agent needs Git access for this example. Each completed foreman result is fetched and recorded before Briquettes delegates work or completes the item.

**Use a trusted development network.** Authentication, issuer trust, and authenticated webhook identity are deliberately deferred. The REST and callback endpoints currently have no authentication.

## Submit and read

```sh
curl -sS http://localhost:8000/api/work-items \
  -H 'Content-Type: application/json' \
  -d '{"title":"Research a topic","description":"Summarize this supplied context: ...","repository":"briquettes-demo"}'
# {"work_item_id":"..."}
curl -sS http://localhost:8000/api/work-items/<work-item-id>
```

Submission returns HTTP 202 after Temporal accepts the workflow; it does not wait for an agent. `GET /healthz` checks the HTTP listener. The work-item query works during execution and after completion while Temporal retains its history.

Optional settings: `BRIQUETTES_CONFIG` (default `config/briquettes.yaml`), `BRIQUETTES_LISTEN_ADDRESS` (default `:8000`). `KAGENT_URL` and `BRIQUETTES_CALLBACK_URL` are required.

## Verify

```sh
scripts/ci-go.sh
# One opt-in live Temporal smoke test, with fake agents and no model calls:
RUN_TEMPORAL_SMOKE=1 go test ./tests/integration -run TestTemporalResearchLoop -count=1 -v
```

The smoke uses `temporal` from PATH, or `TEMPORAL_CLI=/absolute/path/to/temporal`. To use an existing **dedicated test** namespace instead, set `TEMPORAL_SMOKE_ADDRESS` and `TEMPORAL_NAMESPACE` (default `default`). No infrastructure is started or downloaded by default tests.

The default tests exercise real workflow logic with virtual time and local SDK protocol servers. The live smoke verifies Temporal Signals, queries, HTTP callbacks, structured decisions, and the official kagent client against fake agents. **A real homelab kagent/model run remains unverified.**

See [architecture](docs/how-it-works.md), [contracts](docs/workflow-contract.md), [callbacks](docs/events.md), [storage and recovery](docs/operations/storage-and-recovery.md), and [development](docs/development.md). The [approved design](docs/superpowers/specs/2026-11-14-kagent-foreman-design.md) contains the seven explicit diagrams.
