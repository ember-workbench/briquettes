# CI resource usage implementation plan

> **For agentic workers:** Execute inline using superpowers:executing-plans.

**Goal:** Reduce repeated compilation and integration waiting while retaining parallel checks and recovery coverage.

**Architecture:** Run frontend and quality checks before fanning out to tests, race checks, and integration. Run full vet once; retain compiled Go packages in daemon-local volumes and BuildKit cache mounts. Hold mock CI by branch until the recovery test stops the API, then release it and poll every second.

**Tech stack:** GitHub Actions, Bash, Docker/Compose/BuildKit, Go; retain the existing mock GitHub fixture.

## Constraints and decisions

- Preserve required check names, docs-only behavior, per-run isolation, and cleanup ownership.
- Keep `-count=1`; cached compilation must not skip test execution.
- Caches are intentionally persistent and shared only within this repository's daemon/builder.
- Explicit synchronization replaces the timing window; releasing after API recovery would deadlock the outage scenario.
- Add configurable controller/service limits and limit test PostgreSQL containers and compiler concurrency. Container limits do not form an aggregate host limit.
- Use one native Actions matrix with fail-fast for test, race, and integration after one sequential cheap-check job. No custom supervisor or new scripting languages.
- Work on `perf/ci-resource-usage`; do not publish or commit without a request.

## Tasks

- [x] Verify the fixture gate through the existing Go recovery integration test, retaining pending-state observation and outbox recovery assertions.
- [x] Hold the recovery branch before submission; release immediately after API shutdown with cleanup on failure. Set the integration fixture polling interval to one second and verify recovery end to end.
- [x] Gate expensive jobs on frontend and quality, disable implicit vet in test commands, and bound full vet package parallelism. Validate workflow and shell syntax.
- [x] Mount a persistent Go compilation cache in both controller paths and BuildKit compilation steps. Verify two controller invocations reuse the cache while rerunning tests.
- [x] Update README with ordering, synchronization, cache lifecycle, resource settings and limits of verification. Run the full Go verification and integration scripts, inspect the diff, and record results.

## Review focus

- Failed cheap checks must prevent expensive jobs and fail the required aggregate check.
- A failing recovery test must not leave a held branch or a stopped API.
- Unrelated workflow runs must not inherit another branch's hold.
- Compose cleanup must preserve the external build-cache volume.
- Cold caches and race instrumentation may still need substantial resources; do not claim a total host budget from per-container limits.

## Verification notes

- Full vet passed under the default controller budget. Dashboard: 77 tests passed.
- Shellcheck, Compose configuration and actionlint v1.7.7 passed.
- Recovery/outbox/replay test passed in 49.53 seconds with the explicit gate.
- Capped startup exposed the existing Unix-socket readiness race in PostgreSQL; the CI health probe now checks TCP before migration starts.
- Initial test/race packages passed, but editing the running shell script changed Bash's read offset and caused a trailing shell error. Final verification reruns the stable files without editing executing scripts.
- Independent review found no actionable issues.
- Final `scripts/ci-go.sh` passed vet, normal tests and race tests in 157.96 seconds with a warm cache and default caps. This is a local measurement, not a matched comparison with the remote builder.
- Final `scripts/ci-integration.sh` exited zero; the test package took 214.386 seconds with default service/controller caps.
- After cleanup, no containers from these runs remained and `briquettes-go-build-cache` still existed.
