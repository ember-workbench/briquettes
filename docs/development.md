# Development and verification

## Run local tests

From the repository root, use the same Bash scripts as CI. You need Bash,
Go 1.27.1, a running Docker daemon and Docker Compose 2.24.4 or newer.
Node.js is only needed for the additional quality checks.

```sh
scripts/ci-go.sh
scripts/ci-integration.sh
```

| Script | What it runs |
| --- | --- |
| [ci-go.sh](../scripts/ci-go.sh) | Runs vet, the full Go suite and race checks directly on the host |
| [ci-integration.sh](../scripts/ci-integration.sh) | Builds application/test images, starts an isolated stack, runs integration tests including mock recovery and Temporal replay, then cleans up |

Go checks use the host Go toolchain; Testcontainers starts PostgreSQL using the
host Docker daemon. Integration services and their test controller run in Docker,
including when Docker is remote; no host checkout mounts or port forwarding are
needed for that stack. The scripts propagate failures, and the integration script
cleans up its own resources automatically. They need no model, GitHub or registry
credentials.

To select just one Go check:

```sh
scripts/ci-go.sh test
scripts/ci-go.sh race
scripts/ci-go.sh vet
```

### Additional quality checks

The test scripts cover Go and integration verification. CI also runs formatting,
OpenAPI generation, dashboard/asset checks and golangci-lint in its quality job.
When working on those areas, run the relevant checks below from the repository
root. These direct commands require host Go 1.27.1, Node.js 24/npm and
golangci-lint v2.15.0 as applicable.

```sh
gofmt -l api cmd internal pkg tests/integration
go generate ./api ./internal/briquettescli
git diff --exit-code -- api pkg/factoryapi docs/briquettes.1
node --test internal/api/dashboard/*.test.mjs
npm --prefix internal/api/dashboard/artwork ci --ignore-scripts
npm --prefix internal/api/dashboard/artwork run check
golangci-lint run ./...
```

`gofmt -l` must print no filenames; generation must leave no changes. For a
focused Go test while debugging, use `go test -p 1 ./path/to/package -run TestName`
with host Go and Docker available for database tests. The scripts above remain
the standard way to run the suites.

## Continuous integration

The [CI workflow](../.github/workflows/ci.yml) runs on PR creation, updates and
reopening, and pushes to `main`. Change detection, quality checks, Go tests, race
checks, Compose integration tests and the required `test` gate run on GitHub-hosted
`ubuntu-24.04` runners. Only the image publication job uses the
GitHub-hosted `ubuntu-24.04` briquettes.

- PRs and main pushes changing only `docs/` and/or root `README.md` report a
  passing `test` check after change detection, skipping tests, image builds and
  release tagging. Mixed changes, CI changes, empty diffs, and pushes without a
  usable previous revision run the full pipeline.
- Four matrix entries run quality checks, Go tests, race checks and integration
  tests. Any failure cancels the other entries. The required `test` check rejects
  failed or cancelled entries; image publication waits for it.
- Each PR update has its own concurrency group, so later updates neither cancel
  running checks nor replace queued work. Main pushes share a concurrency group.

### Checks and test placement

Quality checks run formatting, reproducible OpenAPI generation, dashboard tests,
icon generation checks and one full golangci-lint pass on the Actions briquettes.
CI uses `golangci/golangci-lint-action@v9` with linter v2.15.0; use that version
locally. Standard linters include govet, errcheck, staticcheck and unused, plus
Revive's `var-naming` rule, across packages and tests without an existing-issues
baseline. Generated code is excluded. The OpenAPI generator's
`ToCamelCaseWithInitialisms` keeps Go `ID`/`URL` casing without changing JSON names.

Unit tests stay beside their modules, as do focused repository I/O tests.
Cross-layer HTTP/database, capture-processing and workflow/Git tests live in
`tests/integration`. Database tests use PostgreSQL 17 through Testcontainers.
Direct `go test` skips opt-in Compose scenarios unless their environment flags
are set; use the integration script to run them with the required stack and
settings. The nested `tests/fixtures/slug-project` module starts with an
unimplemented function; its acceptance tests run on the generated candidate.
Go package execution is serialized within each test job because database-owning
packages share a Testcontainers reaper session. Test commands disable implicit
vet; the quality entry's linter includes govet.

### Mock stack and isolation

The integration script uses [tests/ci/compose.yaml](../tests/ci/compose.yaml),
with local Git storage and deterministic agent/`gh` fixtures. It tests real commits
and pushes, a deliberately rejected first push, pending/failed/passing CI, API
outages, A2A submission, worker/session recovery and replay without external
model or GitHub calls.

The older `compose.mock.yaml` override is incompatible with the current base
Compose worker layout: it references a `development` service that no longer
exists. Use the integration script for mock tests; the legacy override is not a
supported interactive-demo command.

### Test resources, output and caches

Each integration run/job owns separate images, volumes and networks; cleanup
never prunes the shared daemon. `TEST_NAMESPACE` overrides its run namespace when
you need a predictable resource name. Scripts omit passing Go package summaries
and integration `-v` output, retaining failure diagnostics. Build/integration logs
print on failure. Mock GitHub CI polls every second; the recovery fixture holds
its branch pending until the API stops, preserving the outage/outbox scenario.

Host Go checks use the briquettes's Go build cache, restored by `actions/setup-go`.
The integration controller keeps compiled packages in Docker volume
`briquettes-go-build-cache` (`GO_BUILD_CACHE_VOLUME` overrides the name).
Integration Compose treats it as external so cleanup preserves it within the
briquettes's lifetime. `-count=1` still executes tests every run. Application builds
have a separate BuildKit cache. Switching daemons/builders or pruning caches makes the next build cold.

### Resource budgets

| Scope | Default | Override |
| --- | --- | --- |
| Integration test controller | 2 CPUs, 3 GiB RAM, swap disabled | `GO_TEST_CPUS`, `GO_TEST_MEMORY` |
| Go runtime per test process | `768MiB` soft target | `GO_TEST_GOMEMLIMIT` |
| Vet package concurrency | 2 | `GO_VET_PARALLELISM` |
| Image Go compilation | 2 packages, `GOMAXPROCS=2` | `GO_BUILD_PARALLELISM` build argument for packages |
| Integration service | 0.5 CPU, 256 MiB | `CI_SERVICE_CPUS`, `CI_SERVICE_MEMORY` |
| API / development worker | 512 MiB each | `CI_API_MEMORY`, `CI_DEVELOPMENT_MEMORY` |
| Temporal | 1 CPU, 768 MiB | `CI_TEMPORAL_CPUS`, `CI_TEMPORAL_MEMORY` |
| Workspace manager | 1 CPU, 512 MiB | `CI_WORKSPACE_CPUS`, `CI_WORKSPACE_MEMORY` |
| Testcontainers PostgreSQL | 0.5 CPU, 256 MiB each | Defined by test fixtures |

Container budgets apply per container, not across concurrent workflow runs.
Host Go checks use the GitHub runner's CPU and memory limits. Compiler
settings reduce demand without imposing a hard BuildKit limit. Supply Actions
resource overrides through job/workflow environment settings.

### Published images

Same-repository PRs publish runtime and workspace-transfer helper images with
`dev-pr-<number>-<short-sha>` and `sha-<short-sha>` tags. Main publishes
`0.<run-number>.0`, `latest` and `sha-<short-sha>`. Fork PRs validate tests and
image builds without publishing. Image paths and the briquettes label live in the
workflow. Registry access uses the deployment's existing no-login setup; tests
need no model, GitHub or registry credentials.

Dashboard installation and icon generation are documented in the
[dashboard README](../internal/api/dashboard/README.md). Test fixtures document
their own [agent event protocols](../internal/events/testdata/README.md) and
[demo project acceptance criteria](../tests/fixtures/slug-project/README.md).

## Application releases

After both application and transfer-helper images are published successfully on
main, CI creates a `v0.<github.run_number>.0` tag at that exact source
commit. Both images carry that same tag; the existing `0.<build>.0`, `sha-*` and
`latest` tags remain available. Same-repository PR builds publish
`dev-pr-<number>-<sha>` image tags but do not create Git tags; use the PR head
commit SHA to run a specific CLI revision. A rerun accepts an existing release
tag only when it points to the same commit; tags are never moved. The image job passes its exact
version and revision to the tagging job, which creates the GitHub reference
directly without checking out the repository again. Reference creation is atomic;
an existing or concurrently created tag is accepted only when it resolves to
that exact revision.

CI injects `APP_VERSION` and `APP_REVISION` into image builds. The API logs this
shared build identity at startup, and `mr version` compares the local client and configured server on two lines. Go installs
from release tags use Go module version metadata; checkout builds fall back to
VCS revision/dirty metadata and `devel`. The OpenAPI contract version is separate.

The CLI manual is generated from the command help and embedded OpenAPI contract
with `go generate ./internal/briquettescli`; regenerate the API first after contract
edits. CI checks reproducibility of both artifacts.

The repository also serves as a Homebrew tap through `Formula/briquettes.rb`.
Its HEAD-only formula builds main and installs both command names and man pages.
It intentionally does not claim stable bottles or arbitrary PR version switching;
use commit-pinned `go run`/`go install` for PRs and specific releases.
