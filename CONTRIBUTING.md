# Contributing

Use the Go version in [go.mod](go.mod). Install Helm 4 and Bash for the chart
tests. Put Helm on `PATH` or set `HELM_BIN` to its location.

## Skillsaw setup

Use Node.js and npm. Git ignores the local Skillsaw skills and rules.
Run these steps from the repository root in a fresh checkout.
The [project configuration](.skillsaw/config.json) comes from Git.

1. Install the development dependencies from [package-lock.json](package-lock.json).

   ```sh
   npm ci --include=dev
   ```

2. Copy the Skillsaw skills and rules into the checkout.

   ```sh
   npx --no @skillsaw/cli install
   ```

3. Check that Skillsaw can read the project configuration.

   ```sh
   npx --no @skillsaw/cli livery show
   ```

## Code health and lint

CI requires a Skillsaw score of 86 or more for Go, the web application, and both together.
Each changed source or test file that Skillsaw scores must also reach 86.
The aggregate scores exclude tests and generated code.
The check skips `.mts` files and changed files without functions.

1. Install Lizard 1.26.2 in a Python virtual environment.
2. Activate the environment.
3. Run `node scripts/report-code-health.mjs HEAD --base origin/main --enforce` to check committed changes.
4. Run `npm ci --prefix web` to install the web dependencies.
5. Run `npm --prefix web run lint` to check the web source and tests.
6. Install golangci-lint at the version in the [CI workflow](.github/workflows/ci.yml).
7. Run `golangci-lint run ./...` to check the Go source and tests.

The [golangci-lint configuration](.golangci.yml) enables the standard linters.
The [ESLint configuration](web/eslint.config.mjs) enables the recommended Ember rules and the
template rules of ember-template-lint.
The [baseline](web/eslint-suppressions.json) tracks suppressions for brace errors by file.
CI rejects an increase in any count.
After you correct an existing error, run `npm --prefix web run lint -- --prune-suppressions`.
Include the smaller baseline in the same change.

## Documentation

Aim for 80% compliance with ASD-STE100 across the documentation.
Use the terms in the [glossary](GLOSSARY.md). Use short sentences
and the active voice. Use approved words and meanings, technical names, and
technical verbs. Use at most 20 words for an instruction and 25 for a
description. Use one instruction per numbered step. Give the necessary
conditions before the steps. Give the results after the steps.

Use the [document map](AGENTS.md#documentation) to find the owner of a fact.
Use the chart and skill guides for their respective configuration and packaging.
Link to the source of exact values, tool signatures, and limits. Update a guide
only where its reader's steps or system boundaries change. Replace obsolete or
repeated text. Keep decisions, plans, test evidence, and release history in
their project records. Keep current installation, upgrade, and recovery
procedures in the operations guide.

Use synthetic data and reserved example domains in examples. Remove personal
information, credentials, private URLs, account IDs, and deployment identifiers.
Apply this rule to the docs, site, diagrams, screenshots, and copied logs.
Use relative links for this repository. Document Briquettes. Use public
product and protocol names to describe its integrations.

Run `npm run check:docs` to check prose and local Markdown links.

## Engineering rules

### Project stage and compatibility

Treat Briquettes as a prototype until the user changes this policy.
Replace old behavior directly when the design changes. Preserve backward
compatibility only when the user requests it. This rule applies to API contracts,
configuration, prompts, persisted work item and job records, and internal
interfaces.
Do not add legacy modes, adapters, parallel execution paths, or migration
scaffolding solely to preserve old behavior. Update the tests and docs to match
the new behavior.

### Branches and commits

Use semantic branch names in the format `<type>/<short-kebab-case-description>`.
For example, `feat/execution-history` or `fix/worker-recovery`.
Use Conventional Commits with the format `<type>(<optional-scope>): <description>`.
Use types such as `feat`, `fix`, `refactor`, `perf`, `docs`, `test`, `build`, `ci`,
and `chore`. Keep each commit focused on one change. Describe its result or purpose.

### Constants

Represent fixed sets of states and categories with enumerations or typed
constants. Reuse the existing type for the same concept.

Use named constants for domain rules, protocol values, filesystem conventions,
timeouts, sizes, retry policies, and operational limits. Ordinary arithmetic,
indexing, and language or API conventions can use literals. Define each constant
in the package that owns its meaning. Reuse those constants across validation,
dispatch, registration, and loading. Keep unrelated values separate, even if
their current values are equal. Use literal expected values in tests of external
contracts. This prevents a change to a production constant from also changing
the expectation.

### Responsibilities

Apply SOLID principles in Go. Give each module one responsibility. Extend
behavior through existing extension points. Preserve contracts when you
substitute implementations. Keep interfaces small and use abstractions when
substitution is necessary. Add abstractions for actual responsibilities and
variations.

HTTP handlers translate transport requests and responses. Application services
implement behavior. Repositories manage persistence. Reuse existing modules.
Add a layer when it has a distinct responsibility. Define small interfaces at
consumers when substitution or testing requires them. Otherwise, use concrete
types. Construct dependencies in the executable composition roots.

Keep domain and agent-facing interfaces independent of infrastructure. Describe
requests, work items, assignments, findings, and completion in application and
agent contracts. Keep kagent protocol types and behavior in integration adapters.
You can use an external identifier's value. Name it for its domain purpose.
Avoid redundant ID aliases and translation layers.

### Dependencies and integrations

Before you write protocol or integration code, check for an existing client,
SDK, or library. Prefer supported official packages or widely adopted packages
with active maintenance and a good security record. Check their current APIs
and compatibility with the project before you add a dependency.

### Go implementation

Use `gofmt` to format Go code. Arrange imports in three groups with blank lines
between them. Use standard-library imports first, third-party imports second,
and module-local imports third. Sort each group. When `goimports` is available,
use the module's local prefix and keep `gofmt` formatting.

Write GoDoc comments for exported production symbols and new packages. Start a
symbol comment with its name. Explain the purpose and contract, including
ownership, cancellation, side effects, and errors where necessary. Update the
comments when behavior changes.

Keep prompts and instruction templates in separate files. Use `go:embed` for
prompts that Briquettes needs at runtime. Pass request-specific values as data.

Keep authored JSON Schemas in separate `.json` files. Use `go:embed` for schemas
that Briquettes needs at runtime. The owning module compiles and validates them. See the
[MCP input schemas](internal/mcpserver/schemas/). Use generators for generated
transport schemas.

Use supported APIs and dependencies. Use a deprecated API only if no supported
alternative is available. Document the reason and the condition for removal.
Replace deprecated usages when you change the affected code.

Pass request and job contexts to I/O operations. Make ownership and closure
of streams, connections, goroutines, and transactions explicit. Limit memory
use when you read or stream data. Handle errors explicitly. Preserve cancellation
and error classification. Wrap errors with `%w` when callers need `errors.Is`
or `errors.As`. Use standard-library HTTP methods and status constants.
Keep changes focused on the requested behavior.

### Structured logging

Configure JSON `log/slog` output in executable composition roots. Use logging
calls with a context during request and job I/O. Start a log scope at each
lifecycle boundary. Add validated job and invocation identity as soon as it is
available. Pass identity explicitly across HTTP and worker boundaries. A Go
context does not cross processes.

### HTTP contracts

Define REST changes in the checked-in OpenAPI contract first. Generate the Go
wire types, routing, interfaces, and clients from that contract. Keep application
types independent of generated transport types. Use the standard-library
`net/http` server. Validate requests and test wire contracts. Follow
[Generated REST contract](#generated-rest-contract) for generation.

### Database changes

Use named SQL parameters for values. With pgx, use `@parameter_name` and
`pgx.StrictNamedArgs` so missing or extra arguments cause errors. Validate and
quote SQL identifiers separately. Do not insert data values into query text.

Use ordered SQL up and down migrations with `golang-migrate/migrate/v4`.
Do not change applied migrations. Run migrations through the migration command.
Verify fresh installation and upgrades with existing data. Repositories own SQL
and transactions. Services determine which operations commit together.

Verify one-time migrations in temporary databases with existing data. Test
fresh installation, upgrade, and down/up behavior. Remove the migration-specific
tests and fixtures after verification. Keep tests for persistence and data integrity.

## Test boundaries

Run the full Go verification suite from the repository root.

```sh
scripts/ci-go.sh
```

CI runs the same command with vet and race detection. It also runs Helm lint.
Unit tests need no external infrastructure, credentials, or model calls.
Run `scripts/ci-go.sh test` for the checks without PostgreSQL integration tests.

| Test | Location | Dependencies |
| --- | --- | --- |
| Unit and transport | Package under test | Substitute external I/O. |
| Repository | Package that owns the SQL | PostgreSQL. |
| Integration | `tests/integration` | PostgreSQL and local protocol fixtures. |
| Chart | Chart test package | Helm and Bash. |

The PostgreSQL tests use Testcontainers with PostgreSQL 17. Each test package
shares a container. Each persistence test creates and drops its own database.
If Docker is unavailable, set `BRIQUETTES_TEST_POSTGRES_URL` to a test PostgreSQL
service. The database role must have permission to create databases.
Verification fails if the database is unavailable.

Use integration tests for work that crosses application layers. Local kagent
and sandbox fixtures let the suite test worker restarts, concurrency,
notifications, file and process operations, and cleanup without live agents.
Use focused live-service tests only for behavior that local fixtures cannot verify.
For example, verify model execution and provider compatibility on a test deployment.

The catalogue integration tests use a local envtest API server and etcd.
Envtest caches its pinned binaries on the first run. Set `KUBEBUILDER_ASSETS`
to use an existing binary directory.

## Generated REST contract

1. Edit the [OpenAPI contract](api/openapi.yaml).
2. Install the web dependencies with `npm --prefix web ci`.
3. Generate the Go and TypeScript contracts.

   ```sh
   go generate ./api
   npm --prefix web run generate
   ```

4. Commit the contract and all generated output together.

Do not edit generated code directly. The [Go generation directive](api/generate.go)
and the [web package](web/package.json) specify the generator versions.
CI checks that generation produces the committed output.

## Build and release configuration

The [CI workflow](.github/workflows/ci.yml) defines the checks, release tags,
and image and chart publication. The [Dockerfile](Dockerfile) defines the
container build.

Install the Helm version in the CI workflow. Run the chart checks locally.

```sh
scripts/ci-helm.sh
```

CI cancels older runs for the same open pull request. Each push to `main` runs
independently. The path filter in the CI workflow determines which changes
require build, test, and publication jobs.
A pull request check compares all changes since the merge base. A push check
compares changes since the previous revision. Initial pushes run all checks.

## Web workspace verification

Use a Node.js version that meets the requirements in the [web package](web/package.json). Run these commands from the repository
root to install dependencies, check types, build, and run tests.

```sh
npm --prefix web ci
npm --prefix web run generate
npm --prefix web run typecheck
npx --prefix web playwright install --with-deps chromium
npm --prefix web run build
npm --prefix web test
```

Build before you run the browser tests. They use the production Go static
handler with assets from `web/dist` and substitute API requests.

| Command | Purpose |
| --- | --- |
| `npm --prefix web run test:unit` | Run Vitest tests without a browser. |
| `npm --prefix web run test:ember` | Run Ember rendering tests in Chromium. |
| `npm --prefix web run test:browser` | Run browser tests against the production Go host. |
| `npm --prefix web test` | Run all three suites in order. |

The type check includes TypeScript and `.gts` templates. To check formatting,
run the following command from `web/`.

```sh
npx prettier --check 'app/**/*.gts'
```

Put framework-independent unit tests beside the code in `*.test.ts` files.
Put Ember rendering tests beside their components in `*.rendering-test.gts`
files. Use the existing Harnessed, Joinery, and Formwright test harnesses for
workspace controls. Wait until focus returns to the control that opened the dialog.

Use Real Enums for fixed sets of workspace states, categories, modes, and
transcript kinds. Reuse the existing enum for a concept. Use enum members in
conditions, enum values in form options and filters, and enum labels for display
text. Keep API values, query data, and stored delivery records as strings.
Convert to an enum member where the presentation or interaction code needs it.

The browser suite writes its Playwright report to `web/test-results/playwright.json`.
Skillsaw reads this report.
In CI, download the report from the `playwright-results` artifact.

To select a workspace browser test by name, use this command.
It writes a separate report and keeps the full report for Skillsaw.

```sh
PLAYWRIGHT_JSON_OUTPUT_FILE=test-results/playwright-focused.json \
  npm --prefix web run test:browser -- run-browser.mjs \
  --grep 'name pattern' --output test-results/playwright-focused
```

For manual acceptance, use a test deployment. Check the features that your change
affects. The automated browser suite uses Chromium. Verify visual contrast,
screen readers, mobile keyboards, and other browser engines separately when needed.
