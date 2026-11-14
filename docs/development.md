# Development

Use Go **1.27.3** (required by the pinned official kagent client). Run `scripts/ci-go.sh` for vet, ordinary tests, and race checks. Default tests need no Docker, database, Temporal server, Kubernetes, credentials, or model. Go's normal test/build caches and package parallelism remain enabled.

## Test boundaries

- Domain/config tests check detached repository bindings, public state, and bounded input/report validation.
- Workflow tests run the real workflow and activity logic in Temporal's in-memory test environment. Only the remote-agent boundary is replaced. Virtual time covers foreman decisions, early/duplicate/mismatched callbacks, result-before-send ordering, unavailable selections, completion without delegation, the five-call budget, and uncertain-send behavior.
- kagent contract tests run the official client against the upstream SDK's local gRPC server and HTTP Agent Card handler. Server tests exercise generated REST validation and callback translation over local HTTP.
- `cmd/api` tests check cancellation and joining active request handlers on shutdown.
- One opt-in smoke runs the full HTTP → real Temporal worker → fake kagent → callback → updated foreman → completion loop. It also checks a completed-workflow read. This proves infrastructure wiring, not model or homelab compatibility.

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

Edit `api/openapi.yaml` first, then run `go generate ./api`. The directive pins oapi-codegen v2.8.0. Commit the contract and generated `pkg/briquettesapi/api.gen.go` together; never hand-edit generated output. The server loads it using `GetSpec()`, the current nondeprecated loader. A2A messages and routing use upstream/official clients. The kagent adapter returns generic answer bytes; work-item code owns JSON Schema validation, result decoding, and domain checks. Briquettes exposes no MCP server.

CI verifies formatting, clean regeneration, vet/tests/race, and `go build -o bin/briquettes ./cmd/api` on PRs and main. PRs do not build or publish container images. After checks pass on a push to main, the release job creates Git tag `v0.<CI-run-number>.0` at the exact checked revision. Reruns accept an existing tag only when it points at that same revision; conflicting tags fail without being moved.

The image job then uses the existing self-hosted `ubuntu-24.04` briquettes to build and push the single `linux/amd64` Briquettes image to `ghcr.io/ember-workbench/briquettes`. It publishes `v0.<number>.0`, `0.<number>.0`, `latest`, and `sha-<full-commit-sha>`, and embeds the release version and source revision in the binary. The CI run number preserves the previous release convention; it is not a Conventional Commits version calculator. Main release/image jobs are skipped on PRs. Git tag creation has job-scoped `contents: write`; registry publishing has job-scoped `packages: write`. Docker layers use the Actions cache. GitHub release objects, dashboard checks, and integration infrastructure remain outside CI. The optional live smoke is a separate command.

Architecture and explicit state/sequence diagrams live in the [approved design](superpowers/specs/2026-11-14-kagent-foreman-design.md). External agent setup and deployment addresses belong in [README](../README.md). Keep technical provider mappings out of public work-item contracts.
