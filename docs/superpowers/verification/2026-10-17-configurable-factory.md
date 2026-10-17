# Factory implementation verification

Implemented on `feat/configurable-factory` from base `996a74e`.

Final scope removes the original PoC pipeline at the user's explicit request.
The shared image builds API, orchestrator, worker and submit executables. The
sample lives only in `tests/fixtures/slug-project` for mock integration.

## Verification

- `go test ./... -timeout 60s`: 12 test packages passed, 18 packages checked.
- `go test -race ./internal/... -timeout 90s`: passed.
- `go vet ./...` and `git diff --check`: passed.
- Docker shared-image build and production/mock Compose validation: passed.
- `FACTORY_INTEGRATION=1 go test ./tests/integration -v -timeout 5m`: passed.
  Real local Git prepare/commit/push, first-push rejection and retry, pending and
  failing CI, one preserved-workspace revision, approval, worker restart, exact
  remote SHA, generated candidate acceptance, A2A triage, and persisted-history
  replay all executed. Container SIGKILL stopped the writing child and released
  its filesystem lock for a replacement process.
- No live model, GitHub, Kubernetes, or secret-store access was used. GitHub CLI
  and native model CLIs are covered with controlled fixtures; deployment owns
  live provider validation and enforced tool/network access.

The fixture's nested module deliberately contains an unfinished function. Its
acceptance tests pass on the generated candidate, not on the untouched fixture.

## Independent review and fixes

One fresh read-only review found ignored files being force-staged, tracked
configuration being deleted by checkpoint restore, reviewer notes being erased,
unsupported ordinary symlinks, and legacy volume discontinuity. All retained
behavior was corrected with failing-then-passing regressions. The legacy finding
was superseded by the explicit removal of that entire compatibility path.
Mechanical Git subprocess cancellation was additionally reproduced and fixed
using the same process-group lifetime owner as native agent invocations.
There are no deferred minor findings.

## Decisions recorded during implementation

The following is the exhaustive chronological record. Later user instructions
supersede earlier compatibility decisions; those earlier entries remain here
for traceability.

- Ruling: Use feature branch feat/configurable-factory in the current checkout because the native managed worktree is outside writable roots — keeps edits within granted filesystem access — cost if wrong: source changes share the original checkout, isolated by branch rather than directory.
- Ruling: Add structured commit_message to implementation and commit contracts per the user's later instruction — ordinary activities own publishing — cost if wrong: a wire schema adjustment before v1 ships.
- Ruling: Treat operator-controlled tool/network isolation as deployment-owned; application validates capabilities and fresh sessions without provisioning Kubernetes/security policy — matches user's explicit responsibility split — cost if wrong: deployment must supply the enforcement promised in the spec.
- Task 2: Ruling: use CandidateRef and AgentReviewInput for new portable messages because legacy Candidate and ReviewInput are already history contracts — preserves compatibility — cost if wrong: extra versioned type names.
- Task 6: Ruling: keep a complete staging checkout and a durable initialization record, copy into the stable empty workspace, then publish repository state — Darwin rejected directory replacement and source path must remain stable — cost if wrong: preparation may recopy staging files after interruption, before any agent runs.
- Task 8: Ruling: response schemas live in internal/agent, not internal/harness — persona response policy belongs to the activity, native adapters only accept a schema — cost if wrong: move three embedded JSON files.
- Task 8: Ruling: use a consumer-side CandidateReader interface with gitops.Materializer supplied at startup — avoids agent importing Git implementation — cost if wrong: one small IO interface to maintain.
- Task 11: Ruling: allow projected symlinks whose resolved targets remain inside the mounted configuration root — ConfigMaps need these ordinary filesystem links — cost if wrong: configuration reads follow operator-controlled contained links.
- Task 9: Ruling: discover runs through paginated gh api rather than the recent-run window of gh run list — avoids missing the exact candidate's run; run view still inspects its exact attempt — cost if wrong: maintain the small GitHub REST response types.
- Task 11: Ruling: run demo acceptance tests on the produced candidate, not the untouched nested demo module — the starter intentionally panics until implementation; root Go tests exclude this nested module — cost if wrong: baseline demo remains intentionally red outside factory execution.
- Final: Ruling: deployment-enforced tool/network permissions and cross-node fencing remain operator-owned — this was explicitly agreed with the user — cost if wrong: deployment must enforce those boundaries.
- Final: Ruling: real model/GitHub access stays outside this verification run — use CLI fixtures and the isolated local remote, avoiding live side effects — cost if wrong: provider/environment integration requires deployment validation.
- Final: Ruling: mechanical Git subprocess cancellation must receive the same process-tree guarantee as harness execution — helper processes can hold a workspace after parent cancellation — cost if wrong: broader subprocess regression coverage and a shared process helper are required.
- Final: Ruling: remove all pre-v1 workflow/activities/binaries/adapter methods/legacy submission and result fields/profiles/volume mounts — user explicitly confirmed no pre-v1 jobs need support — cost if wrong: old histories and legacy transport fields are intentionally unsupported. This supersedes the review's legacy-volume finding and earlier compatibility retention rulings.
- Final: Ruling: keep the Slugify sample only as tests/fixtures/slug-project and remove manufactured demo tasks from production ingress/CLI — sample still verifies real Git and candidate acceptance, while submission remains generic — cost if wrong: callers must supply declared required inputs instead of receiving an implicit demo task.

Unused ignored PoC exports (`output/candidate.patch` and `output/slugify.go`)
were moved intact to `/private/tmp/briquettes-poc-output-kyf9t3rj` during cleanup.

## GitHub CI follow-up

pull request adds native Go tests/race/vet on `ubuntu-24.04`, plus remote-Docker
integration without briquettes bind mounts or host ports. The local CI integration
path passed, and workflow linting passed. A focused read-only CI review found no
Important/Critical findings; manual cleanup must reuse the original
`TEST_NAMESPACE`, as documented.

The first live run (`39048956528`, commit `51ac24d`) passed Go tests, race checks,
vet and image builds. Integration could not start: Temporal reported SQLite
“database or disk is full,” and the Git fixture reported “No space left on
device.” Both failures occurred on writes to remote Docker volumes. Its own
containers, volumes and temporary image tags were cleaned up; no shared-daemon
pruning was performed. The Docker host subsequently showed 3.3 GB available on
its 20 GB root filesystem; inode usage and peak storage need checking.

Follow-up configuration uses failure-only verbose build/integration logging and
publishes same-repository PR image tags matching homelab-images. Publication
still depends on test success. Neither the new PR-image path nor registry push
permissions have been verified until the next successful live run.
