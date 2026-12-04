# Coding conventions

## Project stage and compatibility

Treat Briquettes as an evolving prototype until the user changes this
policy. On pivots, prefer replacing superseded behavior directly. Backward
compatibility is not a requirement unless the user explicitly requests it.
This includes API contracts, configuration, agent prompts, persisted workflow
replay, and internal interfaces. Do not add legacy modes, compatibility adapters,
parallel old/new execution paths, or migration scaffolding solely to preserve a
superseded design. Update documentation and tests to the resulting behavior.
Apply this default without repeatedly asking for compatibility decisions.

## Branches and commits

Use semantic branch names: `<type>/<short-kebab-case-description>`, such as
`feat/execution-history` or `fix/worker-recovery`. Use Conventional Commits:
`<type>(<optional-scope>): <description>`, with types such as `feat`, `fix`,
`refactor`, `perf`, `docs`, `test`, `build`, `ci`, and `chore`. Keep commits
focused on one reviewable change and name the resulting behavior or purpose.

## Constants

No magic numbers or strings for domain rules, protocol values, filesystem
conventions, timeouts, sizes, retry policies, or operational limits: use named
constants. Ordinary arithmetic, indexing, and language/API idioms do not need
artificial constants. Define each constant in the package that owns its meaning
and reuse existing constants across validation, dispatch, registration, and loading.
Keep unrelated values separate even when their current literals happen to match.
Tests should use literal expected values when checking an external contract, so
changing a production constant cannot silently change the expectation too.

## Responsibilities

Apply SOLID principles in practical Go terms: give modules one cohesive
responsibility, extend behavior through established seams, preserve contracts
when substituting implementations, keep consumer interfaces narrow, and depend
on behavioral abstractions where substitution is needed. Introduce abstractions
for actual responsibilities and variation rather than speculative patterns.

Keep HTTP handlers focused on transport translation, application services on
behavior, and repositories on persistence. Reuse existing modules and add a layer
when it owns meaningful behavior. Define narrow interfaces at their consumers
when substitution or testing needs them; otherwise prefer concrete types.
Keep dependency construction in the executable composition roots.

Keep domain and agent-facing abstractions independent of infrastructure.
Agent prompts, tool names, arguments, results, and application contracts should
describe requests, work items, assignments, findings, and completion rather than
Temporal workflows or kagent execution mechanics. Keep provider protocol types
and behavior at integration boundaries. Reusing an external identifier's value
is fine; name and explain it by its domain purpose without adding needless ID
aliases or translation layers. Apply this boundary in implementation and review
without requiring repeated reminders.

## Go implementation

Write idiomatic Go with `gofmt` formatting. Group imports into standard-library,
third-party, and module-local blocks, separated by blank
lines and sorted within each block. Use `goimports` with the module's local
prefix when available to organize imports, then retain `gofmt` formatting.
Write idiomatic GoDoc comments for exported production types, functions,
methods, constants, and variables, plus
package comments for new packages. Start symbol comments with the symbol's
name and explain its purpose, contract, and relevant behavior rather than
merely restating its declaration. Document ownership, cancellation, side
effects, and error semantics where they matter to callers. Update comments
when changing the behavior they describe.

Store agent prompts and instruction templates in separate files rather than
inline Go string literals. Use `go:embed` for prompt files Briquettes needs at
runtime. Supply request-specific values as data instead of duplicating prompt
text in code; prompts deployed only into kagent remain file-based configuration.

Store authored JSON Schemas in separate `.json` files rather than inline Go
literals. Use `go:embed` for schemas needed at runtime and compile/validate them
through the owning module. Keep generated transport schemas generated.

Use supported APIs and dependencies. Do not introduce deprecated code unless
there is no viable supported alternative; document why any unavoidable use is
necessary and what would allow its removal. Replace deprecated usages when
changing the affected code.

Propagate request/activity contexts through I/O. Make ownership and closure of
streams, connections, goroutines, and transactions explicit. Bound memory use
when reading bodies or streaming output. Handle errors explicitly, preserve
cancellation and error classification, and wrap with context using `%w` where
callers need `errors.Is` or `errors.As`. Use standard-library HTTP methods and
status constants. Keep changes focused on the requested behavior.

## Structured logging

Configure JSON `log/slog` output in executable composition roots. Use
context-aware log calls throughout request and activity I/O. Start a logging
scope at each lifecycle boundary and enrich it with validated job/invocation
identity as soon as it is known. Pass identity explicitly across HTTP/Temporal
boundaries; a Go context does not cross processes. Workflow logs must use
Temporal's replay-aware logger.

## HTTP contracts and generation

Define REST changes in the checked-in OpenAPI contract before implementing them.
Generate Go wire types, server interfaces/routing, and clients from that contract;
keep domain/workflow types independent of generated transport types. Use the
standard-library `net/http` server. Keep generated output unedited, pin generation
tools, and check reproducible generation in CI. Validate requests and test wire
contracts in addition to implementing the generated interfaces.

## Database changes

Use named SQL parameters for bound values rather than positional placeholders.
With pgx, use `@parameter_name` and `pgx.StrictNamedArgs` so missing or extra
arguments fail explicitly. SQL identifiers require separate validated quoting;
never interpolate data values into query text.

Manage schema changes through checked-in, ordered SQL up/down migrations using
`golang-migrate/migrate/v4`. Keep applied migrations immutable, run migrations
through an explicit migration command, and verify fresh installation and upgrades
with existing data. Repositories own SQL and transactions; services own when
application operations commit atomically.

## Test placement

For Temporal coordination, prefer the SDK's in-memory test environment and
virtual time, exercising workflow/activity logic with external I/O substituted.
Keep default checks independent of Docker, external infrastructure, and model
calls. Use focused, opt-in live-service tests only for behavior the in-memory
suite cannot establish; follow [test boundaries](docs/development.md#test-boundaries).

Keep unit tests beside the module they exercise. Focused repository integration
tests may also live beside repositories and exercise their SQL and transactions
against PostgreSQL through Testcontainers.

Place tests that compose multiple application layers or execution modules in
`tests/integration`, including HTTP-to-database tests, processing pipelines with
real persistence, and workflows using real activities and Git workspaces. Reuse
the integration suite's fixtures and service lifecycle helpers. Handler tests
with substituted application services remain transport tests beside the handlers.

Verify one-off schema migrations using temporary populated-database checks,
including fresh installation, upgrades and down/up behavior. Remove migration-specific
tests and their scaffolding after verification; retain behavior tests
for application persistence and data integrity.

## Documentation

Update the existing guide that owns the behavior. Keep setup in README, architecture
in `docs/how-it-works.md`, contracts in `docs/workflow-contract.md` and `docs/events.md`,
and storage/recovery in `docs/operations/storage-and-recovery.md`.

## Agent skills

### Issue tracker

Track work in local Markdown under `.scratch/<feature>/`.
Read `docs/agents/issue-tracker.md` when creating, fetching,
updating, or completing tickets, including work inherited from Superpowers.

### Triage labels

Use the default five triage roles. Read `docs/agents/triage-labels.md`
when assigning or changing triage status.

### Domain docs

Use a single-context layout. Before exploring domain behavior or
recording decisions, read `docs/agents/domain.md`.
