# Organize domain packages by aggregate ownership

Group changes by the domain rules they must preserve. Work items own their
team assignments, expert assignments and conversation bindings. Sandboxes
and delegations each have a separate lifecycle because cleanup and delivery
can continue settling after a work item closes.

## Consequences

- `config` describes available agent teams. `workitems` owns the retained
  roster, expert discovery and changes to conversation bindings.
- `conversations` can read bindings directly through a narrow interface.
  Membership checks should stay independent of task history and sandbox state.
- `delegations` owns requests to experts, message delivery and response
  events. The agent platform owns task execution and conversation history.
- `sandboxes` owns preparation and cleanup, including late provider results.
- `actors` records identities for attribution. `auth` authenticates callers.
  Each aggregate enforces the permissions relevant to its operations.

Use `delegation_id` for Briquettes's identifier across tool contracts, read
models and storage. Reserve task identifiers for the agent platform's
execution. A callback identifies the delegation in its destination and
the provider task in its payload.

## Package ownership

Keep narrow interfaces beside their consumers. A package shared by multiple
features should own a cohesive responsibility, such as durable job execution
or database access. Avoid a standalone package just to collect interfaces.

For example, `workitems` needs transaction scopes for both creation and
existing items. `delegations` and `sandboxes` need only the existing-item
scope. Each defines the contract it consumes. `postgres` implements them
and `cmd/api` injects one manager. The initiating service defers rollback and
commits explicitly. `pkg/pgxtx` owns reusable transaction context handling.
Briquettes-specific row locks and error mapping stay in `internal/postgres`.

## Typed identifiers

Define distinct Go types for work item and delegation IDs in their owning
domains. Each domain owns generation and parsing. Parse external values at
entry points and pass typed IDs through commands, queries and repositories.
Keep validation specific to the identity being supplied, even when two
formats happen to match. A creation request ID serves a different purpose
from the work item ID that Briquettes allocates.

The sandbox for a work item is addressed by the work item ID. Its provider
ID identifies the external runtime and can be absent during preparation.
Keep those identities distinct without inventing a second local key.

## Changes across aggregates

The initiating application service defines the transaction scope and passes
the transaction context to each participating service through a narrow interface.
Each service applies its own aggregate's rules and writes through its own
repositories. Participating operations use the caller's transaction and
propagate errors so the entire change can roll back.

For example, closing a work item and requesting sandbox cleanup commit
together. The sandbox service decides whether to change state and enqueue
deletion. The worker performs the external deletion after commit.

## Commands and queries

Use command query responsibility segregation (CQRS) within the application.
Commands go through the service that owns the change. Reads use narrow query
interfaces and purpose-built read models, with the same authorization rules
as other reads of that data. Queries may join data across aggregates.

Keep domain models separate from read models. Repositories load and persist
the state an aggregate needs to enforce its rules. Query implementations
build views for callers. HTTP and MCP adapters own wire formats, so domain
models carry no transport or database serialization tags.

Commands return only the identifier or outcome the caller needs. Creating a
work item returns its ID, sending an expert message returns the delegation ID,
and requesting a sandbox returns preparation status. Completing or canceling
a work item returns only an error on failure.

When an HTTP or MCP response requires full details, the adapter queries the
read model after the command commits. If that read fails, the change remains
committed. Retry the read using the known ID. A caller recovering an uncertain
creation must reuse the original request ID.

Both paths use the same PostgreSQL database. A query inside a command uses
the transaction context so it can see pending changes. For example, a
conversation lookup reads retained assignment bindings directly, while a
workspace detail query can include sandbox status and delegation history.
