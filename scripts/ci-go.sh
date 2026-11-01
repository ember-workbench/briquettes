#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

namespace="${TEST_NAMESPACE:-local-$(date +%s)-$$}"
if [[ ! "$namespace" =~ ^[a-z0-9][a-z0-9_-]*$ ]]; then
  echo 'TEST_NAMESPACE must contain lowercase letters, digits, underscores or hyphens' >&2
  exit 1
fi
image="local/briquettes-go-tests:${namespace}"
container="briquettes-${namespace}-go-tests"
# Persistent compilation only: -count=1 below still executes every test.
build_cache_volume="${GO_BUILD_CACHE_VOLUME:-briquettes-go-build-cache}"
controller_cpus="${GO_TEST_CPUS:-2}"
controller_memory="${GO_TEST_MEMORY:-3g}"
go_memory_limit="${GO_TEST_GOMEMLIMIT:-768MiB}"
vet_parallelism="${GO_VET_PARALLELISM:-2}"

cleanup() {
  # Remove only this job's controller and image from the shared daemon.
  docker container rm -f "$container" >/dev/null 2>&1 || true
  docker image rm "$image" >/dev/null 2>&1 || true
}

if [[ "${1:-run}" == cleanup ]]; then
  cleanup
  exit
fi
# No command override preserves the image's full local verification suite.
checks=()
test_timeout="${GO_TEST_TIMEOUT:-120s}"
case "${1:-run}" in
  run) ;;
  test) checks=(go test -vet=off -failfast -p 1 -count=1 ./... -timeout "$test_timeout") ;;
  race) checks=(go test -vet=off -failfast -race -p 1 -count=1 ./internal/... ./pkg/... ./cmd/... -timeout "$test_timeout") ;;
  vet) checks=(go vet -p "$vet_parallelism" ./...) ;;
  *)
    echo 'Usage: ci-go.sh [run|test|race|vet|cleanup]' >&2
    exit 1
    ;;
esac

finish() {
  result=$?
  trap - EXIT
  cleanup
  exit "$result"
}
trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# The CLI handles the briquettes's SSH endpoint. Testcontainers inside the controller
# uses the daemon's mounted Unix socket, matching Trollee's backend test setup.
docker build --target verify -f tests/ci/Dockerfile -t "$image" .
# Reap orphaned subprocesses when a selected check runs Go directly as PID 1.
docker run --rm --init --name "$container" \
  --cpus "$controller_cpus" --memory "$controller_memory" --memory-swap "$controller_memory" \
  --env DOCKER_HOST=unix:///var/run/docker.sock \
  --env GO_TEST_TIMEOUT="$test_timeout" \
  --env GOCACHE=/go-build-cache \
  --env GOMEMLIMIT="$go_memory_limit" \
  --env GO_VET_PARALLELISM="$vet_parallelism" \
  --mount "type=volume,source=$build_cache_volume,target=/go-build-cache" \
  --volume /var/run/docker.sock:/var/run/docker.sock \
  "$image" ${checks[@]+"${checks[@]}"} | sed -E '/^(ok|\?)[[:space:]]/d'
