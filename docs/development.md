# Development

Use the Go version declared in [go.mod](../go.mod). Run [scripts/ci-go.sh](../scripts/ci-go.sh) for local verification. Default tests should stay cheap and require no external infrastructure, credentials, or model calls.

## Test boundaries

Use Temporal's in-memory test environment and virtual time to verify coordination, substituting the remote-agent boundary. Protocol tests should use the official client against local SDK servers. This keeps ordinary verification deterministic and independent of a deployed agent system.

The opt-in smoke test uses real Temporal with fake agents to verify the integration boundary. It does not establish model behavior or deployment compatibility.

```sh
# Installed Temporal CLI (tested with 1.10.0); no implicit download:
RUN_TEMPORAL_SMOKE=1 TEMPORAL_CLI=/absolute/path/to/temporal \
  go test ./tests/integration -run TestTemporalResearchLoop -count=1 -v
# Or a dedicated existing test service/namespace, with no other Briquettes workers:
RUN_TEMPORAL_SMOKE=1 TEMPORAL_SMOKE_ADDRESS=localhost:7233 TEMPORAL_NAMESPACE=default \
  go test ./tests/integration -run TestTemporalResearchLoop -count=1 -v
```

The opt-in test skips before creating infrastructure unless enabled. It starts a disposable dev server through Temporal's SDK only when an existing CLI path is available. The existing-service option uses Briquettes's normal task queue; use a dedicated namespace to avoid another deployment consuming test work.

## Generated REST contract

Edit the [OpenAPI contract](../api/openapi.yaml) first, then run `go generate ./api`. Commit the contract and generated output together; do not edit generated code. The [generation directive](../api/generate.go) owns the generator pin.

## Build and release configuration

The [CI workflow](../.github/workflows/ci.yml) owns verification, release tagging, and image publication. The [Dockerfile](../Dockerfile) owns the container build.

See [architecture](how-it-works.md) for responsibility boundaries and [workflow contracts](workflow-contract.md) for the expected agent results.
