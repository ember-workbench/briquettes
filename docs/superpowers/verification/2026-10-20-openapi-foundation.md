# OpenAPI foundation and scoped logging verification

Implemented on `feat/execution-history` in the existing checkout. The existing
REST API and submit CLI use the checked-in OpenAPI contract and generated Go
server/types/client. A2A remains SDK-managed. PostgreSQL, migrations, event
ingestion, Codex capture and the history UI remain subsequent work described in
the execution-history design.

The user additionally approved Findur-style JSON slog output with request and
activity scope enrichment. Request IDs are internal log metadata. Validated job
IDs are attached before repository loading; activity scopes are reconstructed
from invocation data and Temporal activity metadata. Raw scheduler run IDs use
`scheduler_run_id`, preserving `execution_id` for future history identities.

Cancellation checks preserve parent deadlines and cancellation through logging
enrichment. API shutdown cancels request contexts and joins bounded handler
draining before closing shared dependencies. CLI signals cancel HTTP work.
Artifact readers honor cancellation after integrity verification; failures after
response commitment abort the connection, so partial artifacts cannot appear as
successful downloads with an appended JSON error. Real HTTP regression coverage
demonstrates this failure and verifies the fix.

Verified locally:

- `go test ./... -timeout 90s`
- `go test -race ./internal/... ./pkg/... ./cmd/... -timeout 90s`
- `go vet ./...`
- `go generate ./api`, with no changes under `api` or `pkg/factoryapi`
- `gofmt -l api cmd internal pkg tests/integration`, with no output
- `docker compose config --quiet`
- `git diff --check`
- Isolated image build and recovery/replay integration: all three integration
  tests passed in 128.486 seconds after shutdown/artifact cancellation changes.
  The final streaming error hook also passed focused real HTTP and race tests.

A fresh independent review covered the complete migration and logging changes,
then the cancellation follow-up. Its streaming error finding was reproduced and
fixed; the reviewer confirmed no remaining findings. The current API does not
support SSE; preserving direct `http.Flusher` assertions in the response wrapper
is deferred to implementation of streaming endpoints.

No deployment or Loki delivery was tested. JSON records were observed in the
local API and worker container logs. No push, PR or merge was performed.
