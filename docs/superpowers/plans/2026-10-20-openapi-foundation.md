# OpenAPI REST Foundation Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** Make the existing REST API and Go CLI use an authored OpenAPI contract
with generated Go server/client code, preserving current application behavior.

**Architecture:** Generate a public transport package from `api/openapi.yaml`.
Thin strict-server adapters call the existing `internal/api.Jobs` application
interface and artifact store. Keep A2A SDK routing and workflow/domain types
independent of generated code.

**Tech Stack:** Go 1.26, OpenAPI 3.1.0, oapi-codegen v2.8.0,
kin-openapi v0.142.0, oapi runtime v1.7.0, nethttp-middleware v1.2.0,
standard-library net/http. Tool choices follow adjacent Findur.

**Spec:** `docs/superpowers/specs/2026-10-20-openapi-foundation-design.md`.
Read that design, `api/openapi.yaml`, and `AGENTS.md` before implementation.

**Status:** Implemented and verified on `feat/execution-history`. See
`docs/superpowers/verification/2026-10-20-openapi-foundation.md` for checks,
implementation rulings and the user-approved structured logging follow-up.

## Global Constraints

- Existing REST routes/status classes remain compatible; A2A stays SDK-managed.
- OpenAPI is the wire-contract source of truth; generated Go files stay unedited.
- Generate models, std-http routing, strict interfaces, embedded spec and client;
  use skip-prune and keep output in `pkg/factoryapi`.
- Retain `internal/api.Jobs` and `NewHandler(Jobs, Config) http.Handler`.
- Keep workflow/domain/receipt packages independent of generated HTTP types.
- Submission limit is 1048576 bytes; reject extra JSON values/unknown root fields
  with 400 JSON. Accept JSON regardless of missing/non-JSON Content-Type.
- Health timeout is 3 seconds. CLI HTTP timeout remains 45 seconds and error-body
  capture is limited to 4096 bytes.
- Artifacts stream with their stored media type and attachment filename; invalid,
  missing and cross-job references remain 404; corrupt stored data remains 500.
- Preserve arbitrary JSON exports without converting numbers to float64.
- Follow AGENTS.md for package responsibilities, constants, Go ownership/errors,
  and literal external-contract expectations.
- No Fiber, PostgreSQL/history implementation, UI, login, or agent changes in
  this delivery. Later history uses JSON events and golang-migrate v4.20.1.

## Review Focus

- Null/empty results and numeric exports beyond 2^53 survive generated mappings
  without changed meaning (Tasks 1–2).
- Runtime validation preserves 400 JSON errors, body framing/limits, and content
  type compatibility; artifact invalid IDs still return 404 (Task 2).
- Generated `/` registration does not catch unknown paths, change HEAD/method
  behavior, or interfere with A2A SDK routes (Task 2).
- Artifact and error-body readers remain bounded/streamed, close on failure,
  and respect cancellation (Tasks 2–3).
- Reproducible generation and clean-checkout image builds include the new public
  package without requiring generation during image build (Task 4).

## Files and responsibilities

- `api/openapi.yaml`: authored REST contract; `api/generate.go` and
  `api/oapi-codegen.yaml`: pinned-tool generation entrypoint/configuration.
- `pkg/factoryapi/api.gen.go`: generated public types, server and client;
  `pkg/factoryapi/spec_test.go`: authored/embedded contract validation.
- `internal/api/http.go`: composition with A2A and exact generated routing;
  `rest.go`: strict methods; `wire.go`: explicit wire/application conversion;
  `validation.go`: body/schema/error compatibility; `artifact_response.go`:
  streaming response visitor. Retain `jobs.go`, `submission.go`, `messages.go`
  as application code, including types still used by A2A.
- `internal/api/rest_test.go`, `validation_test.go`, `artifact_response_test.go`:
  generated HTTP contract regressions; reuse existing API fixtures where suitable.
- `cmd/submit/client.go` and `client_test.go`: generated REST-client adoption,
  preserving A2A and CLI application values; `cmd/submit/main.go`: propagate
  generated-client construction failures.
- `go.mod`, `go.sum`, `.github/workflows/ci.yml`, `Dockerfile`,
  `tests/ci/Dockerfile`, `README.md`: tool/dependency pins, generation checks,
  package availability in builds and public usage instructions.

## Task 1: Authoritative contract and generated Go package

**Files:** `api/openapi.yaml`; create `api/generate.go`,
`api/oapi-codegen.yaml`, `pkg/factoryapi/spec_test.go`; generate
`pkg/factoryapi/api.gen.go`; modify `go.mod`, `go.sum`.

**Interfaces:**

- Package `github.com/ember-workbench/briquettes/pkg/factoryapi` exposes
  generated `StrictServerInterface`, operation request/response objects,
  `HandlerWithOptions`, `NewStrictHandlerWithOptions`, `Client`, `NewClient`,
  and `GetSpec`. The authored operation IDs fix generated method names.
- Preserve `JSONValue` as `encoding/json.RawMessage` through the checked-in
  OpenAPI type mapping. Domain structs are not aliases of generated structs.
- `api/generate.go` has package `api` and
  `//go:generate go tool oapi-codegen --config=oapi-codegen.yaml openapi.yaml`.
- Config package is `factoryapi`, output `../pkg/factoryapi/api.gen.go`; enable
  models, std-http-server, strict-server, embedded-spec, client, skip-prune.

- [x] **Write contract tests:** `TestOpenAPIContract` loads the authored document
  and generated embedded document, validates both, and compares canonical JSON.
  Assert precisely these operation IDs:

  ```go
  want := []string{"CancelJob", "DownloadArtifact", "GetHealth", "GetJob", "GetServiceInfo", "SubmitJob"}
  require.Equal(t, want, sortedOperationIDs(doc))
  require.Equal(t, "3.1.0", doc.OpenAPI)
  ```

  `TestJSONValuePreservesPrecision` round-trips the literal
  `{"nested":{"number":9007199254740993},"nil":null}` through generated
  StepResult exports and asserts the integer's exact encoded decimal value.
  Keep helpers test-local; do not add production introspection abstractions.
- [x] **Run the tests before generating:**
  `go test ./pkg/factoryapi -run 'TestOpenAPIContract|TestJSONValue' -count=1`.
  Expected failure: the generated package/functions/types do not yet exist.
- [x] **Pin and generate:** add the oapi-codegen v2.8.0 Go tool dependency and
  the three runtime/validation dependencies at the versions above. Add the
  generation files, run `go generate ./api`, then `go mod tidy`. Resolve any
  generator incompatibility in the authored schema/configuration, never by
  editing generated output. Inspect the generated binary response visitor and
  raw JSON types before the next task.
- [x] **Verify:** run the focused tests, then `go test ./...`. Regenerate again
  and compare output byte-for-byte. Existing application tests remain green.
- [x] **Checkpoint:** review the contract/generated public interface and commit
  this task's files with `feat: define generated REST API contract`. Keep any
  unrelated work out of the commit; no push or PR is part of this plan.

## Task 2: Generated strict REST adapters with behavioral parity

**Files:** modify `internal/api/http.go`; create `rest.go`, `wire.go`,
`validation.go`, `artifact_response.go` and their focused tests. Reuse
`internal/api/jobs_test.go` fixtures and preserve existing A2A tests.

**Interfaces:**

- `newRESTHandler(jobs Jobs, config Config) http.Handler` composes generated
  routing, strict methods, runtime validation and shared error hooks.
- `restServer` implements `factoryapi.StrictServerInterface`; each method has
  the generated `(context.Context, OperationRequestObject)
  (OperationResponseObject, error)` signature for the six operation IDs.
- Explicit conversion helpers in `wire.go`:
  `fromWireRequest(factoryapi.JobRequest) Request`,
  `toWireSubmission(Submission) factoryapi.Submission`,
  `toWireStatus(Status) factoryapi.JobStatus`, and
  `toWireResult(execution.Result) factoryapi.ExecutionResult`.
  Convert nested progress/visits/invocations by fields and preserve RawMessage
  exports. Preserve nil collections and omitted optional status members.
- `exactRootMux` wraps `*http.ServeMux` and satisfies the generated `ServeMux`
  interface. Its `HandleFunc` rewrites only generated `GET /` to `GET /{$}`;
  other generated registration patterns pass through unchanged.
- `artifactResponse` implements
  `VisitDownloadArtifactResponse(http.ResponseWriter) error`, owning its reader,
  content type, content disposition and success/error response status. It closes
  the reader after visiting, including write/cancellation errors.
- Preserve `NewHandler` as the public composition function. Mount SDK A2A/card
  routes on the same mux; generated REST middleware does not process SDK routes.

- [x] **Write generated-adapter tests:** `TestGeneratedRESTAdapterRoundTrip`
  mounts `newRESTHandler` on an httptest server and exercises the generated
  client, backed by a small `Jobs` fake. Assert literal 202 submission/status URL,
  running progress, completed history, cancellation response, health 200/503,
  and 400/404/500 application error classes. The fake counts calls so malformed
  requests are proven not to reach business work.

  ```go
  require.Equal(t, 202, response.StatusCode)
  require.JSONEq(t, `{"job_id":"job","status_url":"/jobs/job"}`, body)
  ```

  Validate response bodies against the operation response schemas with
  kin-openapi test helpers. Round-trip null/empty history, omitted result/progress,
  nested RawMessage exports, and the large integer from Task 1.
- [x] **Write the compatibility cases:** table-driven submission cases cover
  unknown root fields, malformed/trailing JSON, exactly-at/over 1048576 bytes,
  missing Content-Type and `text/plain` carrying valid JSON. Use a fake accepting
  Jobs implementation for boundary-size tests, separating HTTP size policy from
  workflow input validation. Invalid cases assert 400 `application/json` and
  an `error` field; valid JSON with missing/non-JSON Content-Type still submits.
  Test invalid job paths returning 400 for status/cancel and 404 for artifacts.
  Assert unknown GET/POST paths are 404, unsupported methods on known routes are
  405, root is exact, and HEAD on GET routes remains supported.
- [x] **Write streaming tests:** `TestArtifactResponseStreamsAndCloses` uses a
  gated io.ReadCloser to prove bytes are written before EOF and closure occurs
  on both success and writer failure. Test actual content type/disposition,
  binary bytes, missing/cross-job/corrupt artifacts and literal status classes.
  Keep existing `TestDurableArtifactDownload` and REST/A2A parity tests.
- [x] **Run the focused tests before implementation:**
  `go test ./internal/api -run 'TestGeneratedREST|TestRESTSubmission|TestRESTRouting|TestArtifactResponse' -count=1`.
  Expected failure: the new strict-adapter/streaming seam is not implemented.
- [x] **Implement the adapters and middleware:** load/validate the static
  generated spec once when composing the handler; use nethttp-middleware for
  schema validation. Before submission validation/binding, enforce MaxBytesReader,
  decode one RawMessage and require EOF, rewind the bounded body, and normalize
  its Content-Type to JSON on a cloned request. Use the generated request schema
  for root/field validation. Map all body/schema/binding errors to 400 JSON;
  generated response failures map to 500 JSON. Keep ordinary unknown-path/method
  responses compatible with net/http. Business errors map by errors.Is using
  the existing error classes. Health retains its 3-second child context.

  Map strict-method results to generated typed responses. Implement artifact
  success/404/500 through the response visitor with the existing verified store
  read, actual media type, `attachment; filename=<id>`, and original 404 text.
  Remove the replaced handwritten REST methods/DTOs, retaining shared JSON/error
  functions only where non-generated routes or hooks still need them.

  Put body limit, health timeout, JSON media type/header values and service
  descriptor constants in their owning API package; reuse existing execution
  identity validation. Tests continue to use literal expectations.
- [x] **Verify:** run the focused tests, all `./internal/api` and `./cmd/submit`
  tests, and `go test -race ./internal/api`. Confirm application/workflow packages
  still do not import `pkg/factoryapi`. Inspect generated routing and artifact
  reads for accidental response buffering.
- [x] **Checkpoint:** review and commit only this task's files with
  `refactor: serve REST through generated strict handlers`.

## Task 3: Adopt the generated Go client in the submit CLI

**Files:** `cmd/submit/client.go`, `client_test.go`, `main.go`; create
`cmd/submit/wire.go` for explicit CLI application/wire conversion if it keeps
client.go focused. No changes to the A2A SDK implementation.

**Interfaces:**

- Change the private constructor to
  `newJobClient(string, bool) (*jobClient, error)` so generated-client/base-URL
  construction failures are returned explicitly. Update `run()` and test callers.
  Preserve `(*jobClient).submit(context.Context, api.Request) (api.Submission, error)`,
  and `(*jobClient).status(context.Context, string) (api.Status, error)`.
- Add a concrete generated `*factoryapi.Client` member to jobClient for REST,
  constructed using `factoryapi.NewClient` and `WithHTTPClient(client.http)`.
  Preserve the existing concrete HTTP client and A2A transport.
- Use generated raw-response operations `SubmitJob` and `GetJob` so non-success
  bodies can be bounded before decoding. On expected success, use generated
  ParseSubmitJobResponse/ParseGetJobResponse and map generated values explicitly
  to the CLI's existing application structs. Always close response bodies.

- [x] **Extend client tests first:** retain `TestConfiguredClientTransportParity`;
  add httptest cases for trailing-slash base URLs, successful submission/status,
  canceled context, a stalled server, non-success JSON and text, oversized error
  body, invalid base URL construction, and an unexpected successful status/missing response body. Preserve
  factory workflow inputs and assert RawMessage/nil-history round trips.

  ```go
  require.Equal(t, 45*time.Second, client.http.Timeout)
  require.ErrorContains(t, err, "HTTP 503:")
  require.LessOrEqual(t, len(capturedErrorBody), 4096)
  ```

  Cancel the stalled request through context instead of waiting 45 seconds.
  Use generated transport in the exercised REST path; keep A2A parity separate.
- [x] **Run the existing/new tests as characterization:**
  `go test ./cmd/submit -count=1`. Existing compatible cases should pass before
  the refactor. Pin any new failing edge case before changing the client; do
  not force an artificial red test merely for a behavior-preserving replacement.
- [x] **Replace the REST transport:** construct/use the generated client and
  explicit wire conversions, preserving base URL, timeout and context behavior.
  Return constructor errors through `run()` rather than panicking or discarding
  them; construct the generated REST client only for the REST transport.
  Handle bounded errors before generated convenience parsing; retain
  `HTTP <status>: <body>` diagnostics. Validate expected successful response
  status/body, close resources, and remove the replaced handwritten REST request
  builder. Keep A2A's SDK and namespaced metadata handling unchanged.
- [x] **Verify:** run `go test ./cmd/submit ./internal/api -count=1` and
  `go test -race ./cmd/submit`. Inspect imports: generated client use belongs to
  CLI transport, not to workflow/domain code.
- [x] **Checkpoint:** review and commit only this task's files with
  `refactor: use generated REST client in submit CLI`.

## Task 4: Reproducible generation, clean builds and documentation

**Files:** `.github/workflows/ci.yml`, `Dockerfile`, `tests/ci/Dockerfile`,
`README.md`; generated-contract tests as needed for final acceptance coverage.

**Interfaces:**

- `go generate ./api` is the documented generation command.
- CI runs that command, then rejects changes/untracked generated output under
  `api` and `pkg/factoryapi`. Check git status as well as diff so newly generated
  untracked files cannot escape the check.
- Both Docker build contexts explicitly copy `pkg` alongside the existing
  package copies. Generated code is committed input; image builds do not invoke
  the generator. No new runtime executable or database is needed.

- [x] **Wire CI/builds:** include `api` and `pkg` in formatting checks, add
  contract validation/regeneration verification before the normal Go suite,
  and include public transport/CLI packages in relevant race coverage. Preserve
  existing integration resource isolation and image publication workflow.
  Add the `COPY pkg ./pkg` dependency in production and test-controller images.
- [x] **Document the public contract/client:** explain where to edit OpenAPI,
  how to regenerate, generated-file ownership, how Go callers construct the
  client, and how to stream/close artifacts. Describe the SDK-managed A2A seam.
  Keep later PostgreSQL/history/JSON capture work clearly separate; do not
  document unimplemented endpoints as available.
- [x] **Run final verification:**

  ```sh
  go generate ./api
  go test ./... -timeout 90s
  go test -race ./internal/... ./pkg/... ./cmd/submit -timeout 90s
  go vet ./...
  docker compose config --quiet
  scripts/ci-integration.sh
  git diff --check
  ```

  Also inspect `gofmt -l api cmd internal pkg tests/integration` and confirm a
  second generation produces identical output. Run the isolated integration
  script only in an environment with Docker; record an explicit limitation if
  unavailable. Local mock verification does not prove deployed Loki delivery,
  which belongs to later capture rollout.
- [x] **Self-review against the spec and AGENTS.md:** confirm every route and
  failure class has coverage, each generated/application conversion preserves
  its wire contract, streams are owned/closed, no domain imports generated HTTP,
  and constants have the correct owner. Remove helpers and imports made obsolete
  by migration. Verify only intended files changed.
- [x] **Checkpoint:** commit the reviewed CI/build/documentation changes with
  `build: verify generated API contracts and client integration`. Request the
  execution method's final independent code review before claiming completion.

## Handoff

The four tasks share one generated contract and are best executed sequentially.
Native execution is recommended for this bounded migration: keep the interface
context in one session, run the focused checks after each task, then use a fresh
reviewer for the complete branch. Subagent-driven execution remains available if
the user prefers a separate implementer/reviewer gate per task.

Review this plan and choose the execution method before implementation. The
history/database implementation receives its own plan after this foundation
ships; the migration library and JSON event decisions are recorded in its design.
