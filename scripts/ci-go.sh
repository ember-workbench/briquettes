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

cleanup() {
  # Remove only this job's controller and image from the shared daemon.
  docker container rm -f "$container" >/dev/null 2>&1 || true
  docker image rm "$image" >/dev/null 2>&1 || true
}

if [[ "${1:-run}" == cleanup ]]; then
  cleanup
  exit
fi
if [[ "${1:-run}" != run ]]; then
  echo 'Usage: ci-go.sh [run|cleanup]' >&2
  exit 1
fi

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
docker run --rm --name "$container" \
  --env DOCKER_HOST=unix:///var/run/docker.sock \
  --volume /var/run/docker.sock:/var/run/docker.sock \
  "$image"
