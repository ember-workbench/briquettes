# Development

## Run local tests

You need Bash, Go 1.27.1, and Docker with Compose 2.24.4 or newer.
From the repository root:

```sh
scripts/ci-go.sh
scripts/ci-integration.sh
```

The first runs vet, tests, and race checks on the host. Database tests use
Testcontainers. The second builds an isolated Docker stack and tests workflows,
recovery, and replay using deterministic agent and GitHub fixtures. It needs no
model or GitHub credentials and cleans up its own containers, volumes, and networks.
Use it for mock testing; the legacy `compose.mock.yaml` override is unsupported.

Run one check with `scripts/ci-go.sh test`, `race`, or `vet`.
For a focused test, use `go test -p 1 ./path/to/package -run TestName`.
Direct `go test` does not run the opt-in Compose scenarios.

## Additional quality checks

Run the checks relevant to your change. Dashboard checks need Node.js 24/npm;
lint uses golangci-lint v2.15.0.

```sh
gofmt -l api cmd internal pkg tests/integration
go generate ./api ./internal/briquettescli
git diff --exit-code -- api pkg/factoryapi docs/briquettes.1
node --test internal/api/dashboard/*.test.mjs
npm --prefix internal/api/dashboard/artwork ci --ignore-scripts
npm --prefix internal/api/dashboard/artwork run check
golangci-lint run ./...
```

Formatting should print no filenames. After changing the OpenAPI contract,
regenerate both API code and the CLI manual and commit the generated output.

## Test placement

Keep unit tests and focused repository tests beside their modules. Put tests
that combine HTTP, databases, event processing, or workflow/Git execution in
`tests/integration`. See [AGENTS.md](../AGENTS.md) for coding conventions.

Dashboard-specific commands live in the
[dashboard README](../internal/api/dashboard/README.md). Fixtures document their
[agent event protocols](../internal/events/testdata/README.md) and
[demo acceptance criteria](../tests/fixtures/slug-project/README.md).

## Continuous integration

The [CI workflow](../.github/workflows/ci.yml) owns job definitions and publication
rules. PRs and main pushes run quality, test, race, and integration checks.
Changes limited to `docs/` and root `README.md` skip tests and builds.

Same-repository PR builds publish `dev-pr-<number>-<sha>` images. Main releases
publish application and transfer-helper images and a `v0.<build>.0` source tag.
Fork PRs validate without publishing. `mr version` shows client and server build
identities; the OpenAPI contract version is independent.

### Test a specific CLI revision

From a checkout at the desired revision:

```sh
go run ./cmd/mr --help
go run ./cmd/mr execution list
```

This uses your existing CLI profiles without replacing the installed binary.

### Test resources

`TEST_NAMESPACE` selects an integration run's resource namespace. The scripts
clean up that run's resources without pruning the shared Docker daemon.
The persistent Go build cache uses `briquettes-go-build-cache` by default;
`GO_BUILD_CACHE_VOLUME` overrides its name.

For resource overrides and current defaults, see
[the Go check script](../scripts/ci-go.sh),
[the integration script](../scripts/ci-integration.sh), and
[the test stack](../tests/ci/compose.yaml).
