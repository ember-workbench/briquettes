# API role packages verification

Approved design: [API role packages](../specs/2026-10-29-api-role-packages-design.md).
Implementation: [plan](../plans/2026-10-29-api-role-packages.md).
Review baseline: `6ac6859`. Implementation branch: `refactor/workflow-packages-inline`.

## Resulting ownership

- `internal/api/server.go` composes dashboard, REST, A2A and common middleware.
- `api/handlers/rest` implements the generated strict interface, routing, request
  validation, wire translation, streaming and artifact transport. It still uses
  `wire.NewStrictHandlerWithOptions` and `wire.HandlerWithOptions`.
- `api/handlers/a2a` owns SDK adaptation and discovery metadata; middleware owns
  authorization and request logging. `handlers/internal/respond` shares response
  serialization and committed-response tracking needed by logging and stream errors.
- `api/services/executions` owns submission/status/cancellation/detail behavior;
  `services/catalog` owns configured repository/workflow listing and pagination.
- `api/repositories/executions` owns submission transactions and execution reads.
  `repositories/events` owns event ingestion, processing, collection and publication
  transactions, including their projections/checkpoints. Both use the caller-owned
  pool and `repositories/internal/publication` counter.
- `internal/events` owns publication metadata binding and application lifecycle
  interpretation; SQL does not decide how continuation affects execution state.
- `api/database` retains connection infrastructure and immutable migrations.
- `api/dashboard` owns the UI, embedded assets, artwork and frontend tests.

## Test ownership

Service-only tests live beside services; protocol-only tests live beside handlers.
Root API tests verify the composed server, including routing, auth, dashboard,
REST/A2A input parity, catalog wiring and interrupted streams. Persistence tests
exercise the concrete repositories. Migration tests remain under database.
Fixtures are local `_test.go` helpers; no production test-support package or
aggregate repository was added. `steps_fixture_test.go` builds a test registry of
real step descriptors for catalog validation and observation presentation.
All 98 pre-existing API/dashboard Go test names remain; 67 changed location.

## Evidence

- Catalog pagination, hidden inputs, detached defaults and cancellation: PASS,
  with missing-implementation RED observed before implementation.
- Shared execution/event publication cursor: PASS; missing-package RED observed.
- Publication identity/correlation binding: RED missing function, then PASS.
- Application lifecycle projection: RED missing function, then PASS; continuation
  maps to running while other states remain unchanged.
- Existing duplicate submission, uncertain start, SQL rollback, checkpoint conflict,
  selected generation, ordering and stream/backpressure regressions: PASS.
- API subtree, all executable packages and integration package: PASS.
- Final isolated full Go test/race/vet suite: PASS (`scripts/ci-go.sh`, exit 0).
- Final isolated recovery/replay suite: PASS (139.085s), including mock execution
  recovery, complete-history Temporal replay, child-process shutdown, isolated
  volumes and report publication across restart.
- Dashboard Node tests: 73 passed. Pinned artwork reproducibility: PASS.
- OpenAPI generation twice: identical SHA-256
  `7f924848cbae108837e40c1392d1e775ce52ac956dbe9782485319809437383e`.
- OpenAPI source and generated harness unchanged from baseline. All 18 files in
  the migration package unchanged byte-for-byte; no migration or reset added.
- Compose configuration: PASS. Exported handwritten declarations have comments;
  goimports and embedlit checks have zero outstanding changes. Diff whitespace: PASS.
- Dependency audit: no obsolete dashboard/execution imports, generated wire imports
  in services/repositories, concrete repositories in services, or SQL/Temporal-client
  imports in handlers. Executable roots retain dependency and resource ownership.

## Fresh review

One independent whole-change review covered `6ac6859..b545f64` plus the final
ownership corrections committed in `a27b902`. It checked cursor/transaction
semantics, duplicate submissions, authorization/path classification, streams,
dashboard moves, dependency direction, documentation and test placement.
No Critical, Important or Minor findings remain. Nothing was declined for review.
The remaining lifecycle normalization was moved from SQL into the events owner;
service/REST-only tests were relocated following the user's placement feedback.

## Decisions

1. Reused the existing semantic feature branch and writable checkout because the
   managed worktree was outside the writable roots and this continues the approved
   refactor. Cost: these changes share a branch with earlier refactoring work.
2. Executed inline without another approval checkpoint because implementation
   was explicitly approved. Cost: routine implementation choices were made within
   the approved design rather than reviewed individually.
3. Kept response serialization and committed-response tracking together in the
   internal respond package, used by REST and logging. This preserves stream abort
   and flush behavior without depending on middleware internals. Cost: the helper
   may need a narrower interface if its consumers later diverge.

No deferred findings. No merge, push, deployment or user-database migration was
performed. Historical implementation records retain their dated context.
