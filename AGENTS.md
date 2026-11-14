# Coding conventions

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

## Go implementation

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
