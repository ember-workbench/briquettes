# Deployment revision verification

## Scope and revisions

Approved [design](../specs/2026-10-17-deployment-revisions-design.md) and
[plan](../plans/2026-10-17-deployment-revisions.md) implemented locally across:

| Repository | Branch | Implementation commit |
| --- | --- | --- |
| briquettes | `feat/configurable-factory` | `066bbfd` |
| homelab | `feat/briquettes-config-mounts` | `a391b2e` |
| briquettes-demo | `ci/pr-and-main` | `197ad82` |

The application retains complete standalone defaults. Its development graph is
prepare, code/commit, push, PR, exact-candidate CI, and review. PR URLs appear in
step exports/history. Homelab owns its separately mounted deployment catalog;
demo runs CI on PR open/update/reopen and pushes to main.

## Application verification

Passed on the final implementation:

- `go test ./... -timeout 90s`
- `go test -race ./internal/... -timeout 90s`
- `go vet ./...`
- `gofmt -l cmd internal tests/integration` produced no output.
- `git diff --check` passed across all three repositories.

Tests cover PR reuse, lost responses, candidate/branch identity, closed and
ambiguous PRs, permission errors, CI pagination, latest reruns/statuses,
app/suite identity, missing/pending checks, failure details, result-size limits,
serial routing, revision feedback, configurable placement, and standalone catalog
loading. Existing clean-commit, fresh-session, and Git handoff tests pass.

The sandbox initially blocked the submit client's localhost HTTP test listener;
the same suite passed when run with localhost access. A writable temporary Go
build cache was used. No production code change was needed for that restriction.

## Local mock integration

`TEST_NAMESPACE=deployment-revisions-20261017-final scripts/ci-integration.sh`
passed on the reviewed application code (`066bbfd`) using the verified local
OrbStack Docker context. It built the application/test images, ran isolated
fixture Git and Temporal services, and passed:

- `TestComposeUsesRemoteFixtureDefinition`
- `TestFactoryMockRecovery` (64.74 seconds), including CI pending/failure/revision,
  PR URL reuse, push retry, and persisted Temporal history replay.
- `TestContainerReplacementStopsChildren` (1.61 seconds).

The integration package completed in 66.355 seconds. Its containers, network,
volumes, and task image tags were cleaned up by the existing integration script.
This is mock verification; the existing local replacement coverage does not
constitute the deferred real-cluster worker restart/recovery test.

## Deployment and demo verification

Local `kustomize build apps/base/briquettes` passed. The rendered catalog was
extracted and loaded with the real application definition package; a differently
named workflow file still resolved by its declared `software-change` name.
Existing ConfigMap-projection symlink tests passed.

Render assertions verified the namespace, two distinct persona PVCs with the
specified storage class, read-only configuration mounts, generated ConfigMap
references, per-persona projected files, native configuration mounts, and GitHub
credential references only on the GitHub worker. Image-copy init containers are
gone; private workspace initialization remains. Container images are unchanged.
A temporary coder-instruction edit changed its ConfigMap hash and the API/coder
pod references, leaving reviewer pod configuration unchanged.

Demo YAML was parsed and checked for the exact PR events/main push filter and
candidate-head checkout expression. `go run main.go` printed `hello world`.

## Independent review

A fresh reviewer inspected the application, homelab, and demo diffs. Two important
findings were reproduced with failing regressions, corrected, and verified green
with the full Go suite:

- Duplicate-PR HTTP 422 followed by transient lookup failure now remains retryable
  so the next activity attempt can find the existing PR.
- Third-party check `output.text` is now included as bounded failure feedback.

One minor test improvement is deferred: the frozen legacy workflow test registers
both CI activity versions rather than exclusively V1 and does not explicitly
assert all historical CI fields. The operation contract test independently pins
legacy V1 dispatch and typed input; new catalog validation rejects those old
parameters. Existing historical production histories were not available for an
independent replay test.

## Operational limits

Nothing was pushed, merged, deployed, or run against a live candidate repository.
No cluster or secret store was accessed. Real worker restart/recovery testing and
another real smoke run remain deferred.

The [authoritative homelab image configuration](../../../../homelab/apps/base/briquettes/kustomization.yaml)
retains its previous tag. Before any deployment, an operator must select an image
containing these new operations and ensure the GitHub worker's credential has
the documented permissions. The new manifests are not ready to deploy with the
old image.

The simple CI gate evaluates reported checks/statuses and discovered suites for
the exact SHA. Empty or unfinished results never pass. It cannot establish
completeness against checks GitHub has not reported or predict later checks;
required-check discovery and repository policy files were deliberately omitted.

Latest check/status identity is selected by monotonically assigned GitHub ID,
which also lets queued reruns supersede completed predecessors without start
timestamps. Distinct apps and suites remain separate. Mounted-catalog verification
used a temporary command calling the real loader rather than copied test source.
