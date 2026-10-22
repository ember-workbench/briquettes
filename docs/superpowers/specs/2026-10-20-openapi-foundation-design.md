# OpenAPI-first REST foundation

Status: Draft for review. First delivery of the execution-history initiative.

## Intent and scope

Make the existing REST API contract-first so Briquettes can generate Go
server interfaces, wire types, and clients before adding centralized execution
history. Preserve the existing application behavior and keep A2A managed by its
SDK. This delivery requires no PostgreSQL, history collector, UI or agent changes.

The companion execution-history design retains the subsequent capture/storage
work. That work will use PostgreSQL and `golang-migrate/migrate/v4` v4.20.1 with
numbered SQL up/down migrations and a standalone Go migration command, following
Findur's migration convention. Findur is the reference project for tooling;
Trollee was an earlier comparison and does not set the selected versions.

## Contract and generation

The checked-in draft contract is `api/openapi.yaml`, using OpenAPI 3.1.0. Use
`oapi-codegen` v2.8.0, matching Findur's checked-in generator configuration and
generated output. Follow its `std-http-server`, `strict-server`, `models`,
`embedded-spec`, and `skip-prune` settings, adding client generation. Keep the
existing Go 1.26 standard-library server. Do not introduce Fiber.

Use Findur's oapi runtime v1.7.0, nethttp-middleware v1.2.0 and kin-openapi
v0.142.0 for generated-code support and request/spec validation. Keep application
error mapping and transport compatibility hooks explicit rather than adopting
Findur's application-specific authentication or HTTP error policies.

Generate into the public Go package `pkg/factoryapi` so external Go clients can
import it. Generate models, std-http server routing, strict server interfaces,
client and embedded specification. Pin the generator through a Go tool directive
and invoke it from `api/generate.go` through `go generate ./api`, following Findur's
authored-contract generation entrypoint. Check generated code and generator
configuration into the repository. No manual edits to output.

Use operation IDs `GetServiceInfo`, `GetHealth`, `SubmitJob`, `GetJob`,
`CancelJob`, and `DownloadArtifact`. The existing SDK-owned `/a2a` and agent-card
routes remain mounted alongside the generated REST router; the OpenAPI contract
describes their relationship rather than redefining JSON-RPC as REST operations.

## Application boundary

### Implementation standards

Follow the repository's `AGENTS.md` rules for responsibilities, Go implementation,
contract generation, constants, and persistence. In this delivery, reuse the
existing Jobs interface and artifact store. Repository work belongs to the later
history/database delivery.

Keep `internal/api.Jobs` and its typed application request/result values. Its
Temporal-backed implementation remains responsible for submission, status,
cancel and health semantics. Implement the generated strict server interface in
thin adapters, with explicit conversion between generated wire types and the
existing application types. Do not make workflow, execution, or receipt packages
depend on generated HTTP code.

Preserve raw JSON operation exports using an arbitrary-JSON schema mapped to
`encoding/json.RawMessage`. Do not round-trip exports through `map[string]any`
and lose integer precision. Preserve nullable history/exports and absent optional
status/progress fields in conversion.

Replace handwritten REST route registration and response DTOs with generated
contracts. Preserve `NewHandler(Jobs, Config) http.Handler` as the composition
boundary, with generated routing and shared error/validation middleware inside.
Configure generated error hooks to return the existing JSON error envelope.

The artifact adapter implements the generated response visitor using an
`io.ReadCloser`, actual stored media type and existing attachment filename header.
Validate the artifact before writing headers, stream its bytes, and close it
after writing even if the client disconnects. The generated client's ordinary
HTTP operation exposes a streaming response; clients must not use a
whole-body-decoding convenience method for unbounded artifacts.

Custom response visitors also leave a supported extension point for future SSE;
this delivery neither adds a history endpoint nor claims that code generation
automatically implements reconnection/stream processing.

## Existing route behavior

| Route | Behavior retained |
| --- | --- |
| `GET /` | Existing service/endpoint information, 200 JSON; exact root only |
| `GET /health` | Temporal health within 3 seconds; 200/503 with `{ok}` |
| `POST /jobs` | Workflow/inputs request, optional job ID; 202 acknowledgement; 400 invalid input; 500 operational error |
| `GET /jobs/{id}` | Current Temporal-backed status/progress/result; 400 invalid ID; 404 absent job; 500 operational error |
| `POST /jobs/{id}/cancel` | Existing cooperative cancellation request; 202 response; same 400/404/500 classification |
| `GET /jobs/{id}/artifacts/{file}` | Stream existing artifact/media type; 404 for invalid/missing/cross-job reference; JSON 500 for corrupt/unavailable stored bytes |

Do not add job-listing, authentication, pagination, history, or database
dependencies in this migration. Existing trusted ingress remains unchanged.
Keep implicit net/http HEAD support for GET routes, unmatched-path 404 and
unsupported-method 405 behavior. Specifically test that a generated root route
does not turn all unknown GET paths into service-information responses.

Submission keeps a 1 MiB body limit, rejects unknown root fields, malformed JSON,
and additional JSON values, and returns 400 JSON for all those failures. Runtime
OpenAPI validation must not substitute 413/415/plain-text errors. Preserve the
current ability to parse JSON when Content-Type is missing or another value:
the submission boundary validates it as JSON before generated binding. Body
framing and unknown-field validation run against the schema before calling Jobs.
Schema validation errors keep the error envelope and status; exact diagnostic
wording is not a public guarantee. Business validation remains in Jobs.

Path constraints remain application validation where status differs by operation:
an invalid job ID is 400 on status/cancel but 404 on artifact retrieval. Do not
apply one global schema pattern that silently changes those status classes.
Workflow input requirements remain repository-workflow-defined. OpenAPI describes
the input map and locator requirements without freezing a demo workflow's fields.

## Generated client adoption

Replace only the handwritten REST transport in `cmd/submit/client.go` with the
generated Go client. Preserve its 45-second HTTP timeout, context cancellation,
configured base URL and workflow/task handling. Keep the current SDK transport
and factory metadata conversion for A2A. The CLI's internal application values
remain stable; convert at the client boundary. Return generated-client
construction/configuration errors through the CLI's existing error path.

Non-success responses retain the CLI's `HTTP <status>: <body>` diagnostic shape
with at most 4096 bytes of error content. Do not let a generated convenience
decoder buffer an unbounded error body before applying this limit. Decode
success responses using generated wire types and check expected status/body.

## Verification and rollout

Validate the OpenAPI document with Findur's kin-openapi v0.142.0, generate from it reproducibly,
and fail CI if regeneration changes checked-in output. Use request/response
schema validation in contract tests, literal expected wire fields/statuses, and
generated-client/server round trips. Generation is not a substitute for runtime
or semantic validation.

Required regression cases: all route status classes; optional/default job IDs;
unknown fields; malformed/multiple/oversized JSON; missing/non-JSON Content-Type;
nil/empty history and arbitrary nested exports including large integers; unknown
paths; method/HEAD handling; streamed artifacts and headers, corrupt/missing and
cross-job artifacts; client cancellation/timeout/error-body limits; and existing
REST/A2A submission/status parity.

Keep the Go suite, internal race suite, vet, formatting, image build and isolated
recovery/replay integration checks. Update CI to include the public generated
package in formatting/race coverage and contract/regeneration checks. Ensure the
Docker build copies the public Go package; it must not depend on downloading a
generator during image build. No database migration is introduced by this work.

Review the design and OpenAPI draft before the task-by-task implementation plan.
The implementation plan pins file responsibilities, adapter signatures, generator
configuration, tests, and verification commands. Do not implement handlers while
the contract is still under review.

## References and local evidence

- Current routes and JSON/error handling: `internal/api/http.go`.
- Application messages and Temporal adapter: `internal/api/messages.go`,
  `internal/api/jobs.go` and `internal/api/submission.go`.
- Existing CLI transports: `cmd/submit/client.go`.
- Findur conventions, inspected read-only in the adjacent checkout:
  `backend/api/openapi.yaml` uses OpenAPI 3.1.0; `backend/api/oapi-codegen.yaml`
  selects models, std-http server, strict server, embedded spec and skip-prune;
  `backend/api/generate.go` invokes the pinned Go tool. Its `backend/go.mod`
  pins oapi-codegen v2.8.0, kin-openapi v0.142.0, runtime v1.7.0,
  nethttp-middleware v1.2.0, migrate v4.20.1 and pgx v5.11.0.
  `.github/workflows/ci.yml` regenerates and checks for a clean diff.
- Findur's generated server stays internal; Briquettes deliberately also
  generates a public Go client package to satisfy the client-generation goal.
  This is an intentional packaging difference, not a copy of its whole layout.
- [Generator project](https://github.com/oapi-codegen/oapi-codegen): generation
  capabilities and strict-server options. Verify capabilities against v2.8.0.
