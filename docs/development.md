# Development

Use the Go version declared in [go.mod](../go.mod). Run
[scripts/ci-go.sh](../scripts/ci-go.sh) for local verification. Default tests
should stay cheap and require no external infrastructure, credentials, or model
calls.

## Test boundaries

Use Temporal's in-memory test environment and virtual time to verify
coordination, substituting the remote-agent boundary. Protocol tests should use
the official client against local SDK servers. This keeps ordinary verification
deterministic and independent of a deployed agent system.

The default messaging tests compose native MCP, an official local A2A
server/client, application services, and production workflows/activities in
Temporal SDK test environments. They verify all five dedicated tool pairs,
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
tagging, and image publication. The [Dockerfile](../Dockerfile) owns the
container build.

## Prompts and schemas

Standing role instructions live in [config/agents](../config/agents/). Homelab
vendors exact copies and records their source revision; edit the Briquettes source
first. Messages supply only the content chosen by the foreman. Tool descriptions
carry operation instructions; role prompts carry ownership and responsibility
rules. The initial researcher, spec, implement, and review identities work only
from supplied conversation context. No repository, execution, or integration
tools are provisioned for them.

Authored [tool-input schemas](../internal/mcpserver/schemas/) are separate JSON
files embedded by the MCP package. SDK tool-output schemas and REST contracts
remain generated. Expert answers are free-form and do not require a task-result
schema.

See [architecture](how-it-works.md) for responsibility boundaries and [workflow
contracts](workflow-contract.md) for the expected agent results.
