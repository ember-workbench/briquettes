# API packages grouped by responsibility

## Intent and agreed choices

Make API responsibilities and dependencies evident from its packages. The user
chose grouping by roles and asked that the dashboard belong under the API.
Handlers translate protocols, services implement application behavior,
repositories own SQL/transactions, and database infrastructure owns connections
and migrations. This is an organizational and responsibility refactor, with no
new API behavior, routes, wire formats, migrations, or data reset.

The structure below is the proposed design for review. Protocol/feature
subpackages and the concrete repository split are implementation recommendations,
not additional choices already made by the user.

## Approaches

1. **Feature-first:** packages such as executions/catalog/events contain their
   own roles. This keeps a feature together, but roles are less obvious at the
   API's top level. The user chose the other approach.
2. **Role-first, selected:** handlers/services/repositories are visible first,
   then cohesive protocol or feature packages. This makes dependencies and
   navigation clear; working on one feature crosses these role directories.

Keep the existing Go module, generated REST contract, standard net/http server,
A2A SDK and executable process split. Keep orchestrator terminology. Do not add
forwarders, compatibility packages, generic service/repository frameworks, or
wrappers that merely pass through to an existing module.

## Target packages

```text
internal/api/
  server.go                      # Thin HTTP composition: routes, dashboard, middleware
  auth/                          # Existing shared bearer protocol/settings values
  dashboard/                     # Move existing embedded UI, artwork and tests here
  handlers/
    rest/                        # Generated REST interface, transport validation/wire mapping
      executions.go
      catalog.go
      events.go
      artifacts.go
      service.go                 # Service-info and health endpoints
      stream.go
      wire.go
      validation.go
    a2a/                         # SDK protocol translation and capability declarations
    middleware/                  # HTTP auth enforcement and request logging
  services/
    executions/                  # Submit/status/cancel, read validation and detail presentation
    catalog/                     # Configured repository/workflow listing, ordering, pagination
  repositories/
    executions/                  # Saved submissions plus application execution reads/detail
    events/                      # Source intake, collection, publication and event queries
    internal/
      publication/               # Shared transactional publication-cursor allocation
  database/
    connection.go                # Pool configuration/opening/schema compatibility check
    config.go
    migrations/                  # Existing explicit migration briquettes and immutable SQL
```

Role directories do not imply one universal Handler, Service or Repository type.
Each concrete package has the dependencies and methods its consumers need.

REST handlers stay in one protocol package with feature-named files because the
generated strict server interface covers the whole REST contract. Splitting that
interface into per-feature packages would add a forwarding dispatcher without
meaningful behavior. A2A has a different protocol interface and merits its own
package. The root API package composes these handlers and middleware; it does not
construct database or Temporal dependencies.

The dashboard is API-owned hosting. Its embedded assets, artwork generator,
package tests and README move together. HTTP asset/navigation URLs and frontend
API contracts stay unchanged.

## Dependency direction and construction

```mermaid
flowchart LR
  Root[cmd/api composition root] --> Services[api/services]
  Root --> Repositories[api/repositories]
  Root --> Database[api/database]
  Root --> Server[api HTTP composition]
  Server --> Handlers[api/handlers]
  Server --> Dashboard[api/dashboard]
  Handlers --> Services
  Repositories --> Contracts[consumer-owned persistence contracts]
  Services --> Contracts
  Repositories --> Pool[caller-owned pgx pool]
  Database --> Pool
```

`cmd/api` opens/checks the pool, loads workflow configuration, constructs concrete
repositories and services, starts event collection/processing, and injects handler
dependencies. Its existing shutdown ordering remains: stop requests/background
work before closing shared Temporal/database resources.

Handlers depend on application operations and view/result types, not pgx, SQL,
Temporal SDK clients or concrete repositories. Consumer interfaces stay narrow
where transport tests or multiple implementations need substitution. Services do
not import concrete repositories. Repositories implement service/event-consumer
interfaces and never import generated HTTP wire types or handlers.

`internal/api/auth` remains independently importable by clients and agent
configuration. Moving HTTP enforcement into middleware must not make this values
package import the server. The same independence applies to `agent/config`.

Existing reusable event ingestion/query/processing behavior stays in
`internal/events`. Handlers may consume those application interfaces directly;
there is no `api/services/events` forwarding layer just to fill a directory.
API-specific execution detail composition remains in services/executions.

## Behavior ownership corrections

### Catalog

Currently HTTP repository listing performs defaults, pagination and ordering.
Move these decisions into services/catalog, which consumes the configured workflow
catalog and returns plain application results. REST retains parameter/result
translation and generated request validation. Workflow resolution and workflow
input/step validation remain owned by workflows/catalog, definition and steps.

Repository listing continues to report configured repositories, including ones
with no executions. Workflow listing continues to hide deployment-injected inputs.

The execution-query `Repositories` method and its SQL path list distinct values
from execution records; no production handler uses that path. Remove this retired
parallel listing implementation and its exclusive tests/interfaces rather than
moving it into another package. Preserve tests of real configured-catalog listing
and execution read/projection behavior.

### Execution application service

Move the current api/executions implementation to services/executions. Submission,
current status, cancellation, page validation, pending-phase derivation and detail
presentation keep their existing contracts. HTTP status URLs and generated wire
mapping stay in handlers. A2A and REST share the same submission/status/cancel
service. Live-status cancellation must continue to propagate.

### Persistence

Replace the broad database.Repository with two concrete repositories:

- **executions.Repository:** Submission, SavePlanAndExecution, ConfirmStart,
  Execution, Executions and Detail. Atomic plan/execution creation, duplicate
  recovery and execution-read ordering stay intact.
- **events.Repository:** Ingest, Record, Events, ExecutionExists, Pending, Publish,
  Reprocess, SessionEvents, CaptureStart, TrackExecution, Collections and
  CommitCollection. It satisfies the existing event/collector consumer contracts.

The split is by persisted operation, not exclusive ownership of individual SQL
tables. Event publication updates execution/visit/session projections as part of
one atomic operation, so events.Repository owns that complete SQL transaction.
It must not call separately committing execution repository methods. Likewise,
CommitCollection must persist originals and its checkpoint in one transaction.

Plan/execution creation remains one execution repository transaction. Services
choose when to invoke those atomic operations; repositories own SQL and transaction
closure. No new UnitOfWork framework or distributed transaction is needed.

Both repositories share the existing pool. Neither opens/closes it. A small
repositories/internal/publication package owns the existing shared cursor-allocation
SQL; both submissions and event publication use that same counter inside their
transactions. It is not a generic SQL utility package. JSON mapping and domain
errors remain explicit at their owners; do not create a catch-all helpers package.

Inspect domain decisions currently embedded in persistence (for example source
correlation/observation-state normalization) and delegate their interpretation to
the existing event/application owner while retaining the atomic SQL write. SQL
repositories must not acquire new workflow-role or source-decoding switches.

Keep pgx.StrictNamedArgs, context propagation, error classification, cursor
monotonicity, selected-generation semantics and rollback guarantees.

## Tests and acceptance

- Keep HTTP/A2A wire-contract tests against the composed server; keep focused
  protocol/wire tests with their handler package. Do not export private helpers or
  add forwarding handlers solely for tests.
- Put persistence integration tests at the repositories role, using the concrete
  repositories through their consumer contracts. Keep isolated database fixtures
  in test files. Private algorithm tests can stay with their concrete repository.
  Do not introduce a production test-support package or a fake aggregate repository.
- Test catalog service ordering, pagination, repositories with no executions and
  declared workflow inputs independently of HTTP, then retain transport checks.
- Retain concurrent duplicate submission, uncertain Temporal start, cancellation,
  event publication rollback, checkpoint atomicity, selected processing generation,
  ordered detail and SSE cancellation/backpressure coverage.
- Move dashboard tests/artwork with it; update generation commands, build contexts,
  CI scripts, imports and current documentation/diagrams. Keep public URLs stable.
- Run full Go tests, affected race checks, vet, dashboard/artwork checks, generation
  reproducibility and isolated mock execution/recovery/replay integration.
- Check dependency direction, no obsolete package imports/forwarding aliases,
  documented exports, consistent imports and zero embedlit suggestions.
- Verify all existing SQL migrations remain byte-for-byte unchanged. No migration
  or truncation is needed for this package refactor; the API remains the only
  database-backed runtime service.

## Scope limits

No redesign of workflow step composition, execution terminology, agent contracts,
authentication policy, transport URLs, database schema, or deployment topology.
Historical design/verification documents retain their dated context; current
README, architecture diagrams and package documentation describe the final layout.
