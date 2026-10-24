# Static factory configuration verification

Validated the configuration and dashboard implementation on
`feat/static-factory-ui`, with functional changes through `17a78cb` and subsequent
formatting corrections.

## Automated checks

- `scripts/ci-go.sh`: passed the complete Go tests, race checks, and vet inside
  the isolated Docker test controller. Database-owning tests used PostgreSQL.
- `scripts/ci-integration.sh`: passed both recovery runs. The expanded run also
  verified a configured repository with no executions, public REST triggering,
  and authenticated history intake. Worker replacement, isolated storage,
  accepted report recovery, and Temporal history replay passed.
- `node --test internal/dashboard/*.test.mjs`: 27 tests passed. These exercise
  actual application orchestration using browser API doubles, including newest
  selection beyond the first history page, empty repositories, named workflow
  selection/submission, direct links, navigation, request deduplication, and
  Jump to top preserving output while pausing following.
- `go generate ./api`: left the checked-in generated API unchanged.
- `gofmt -l api cmd internal pkg tests/integration`: empty.
- `git diff --check ead708f`: clean.

The integration target repository was seeded without `.midnight` workflow or
instruction files. Its instructions came from deployment configuration. Catalog
tests verify distinct instructions for two named uses of one template, default
instruction retention, invalid step references, input validation, projected
ConfigMap symlinks, detached snapshots, and loading worker capabilities without
template files.

The final integration image preceded the query-only change to display the
selected repository workflow name rather than its template in progress. That
change passed a dedicated failing-then-passing Temporal test and the final full
Go/race suite; it does not alter scheduled workflow commands.

## Review and scope

A fresh independent branch reviewer found no Critical or Important issues.
Formatting and fixture trailing whitespace findings were corrected. Removed
repository navigation, URL rename reconciliation, old query-link compatibility,
and infrastructure rollout remain outside the agreed scope. Existing history
API reads remain independent of configured repository availability.

The UI direction was reviewed with the clickable mock. The production flow was
tested through the browser API harness; a production-browser visual inspection
was unavailable in this session. Homelab manifests and live clusters were not
changed or accessed.
