#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

# Each job owns exactly these images, containers, network and volumes. Do not
# prune a daemon shared by other repositories or concurrent workflow runs.
namespace="${TEST_NAMESPACE:-local-$(date +%s)-$$}"
if [[ ! "$namespace" =~ ^[a-z0-9][a-z0-9_-]*$ ]]; then
  echo 'TEST_NAMESPACE must contain lowercase letters, digits, underscores or hyphens' >&2
  exit 1
fi
export COMPOSE_PROJECT_NAME="briquettes-${namespace}"
export FACTORY_IMAGE="local/briquettes-integration:${namespace}"
export FACTORY_TEST_IMAGE="local/briquettes-test-controller:${namespace}"

compose() {
  docker compose -f tests/ci/compose.yaml "$@"
}

cleanup() {
  compose down --volumes --remove-orphans
  docker image rm "$FACTORY_IMAGE" "$FACTORY_TEST_IMAGE" >/dev/null 2>&1 || true
}

if [[ "${1:-run}" == cleanup ]]; then
  cleanup
  exit
fi
if [[ "${1:-run}" != run ]]; then
  echo 'Usage: ci-integration.sh [run|cleanup]' >&2
  exit 1
fi

finish() {
  result=$?
  trap - EXIT
  if (( result != 0 )); then
    compose logs --no-color >&2 || true
    # Report storage only when something failed. The daemon is shared; leave
    # cleanup of unrelated images, volumes and build caches to its operator.
    docker system df >&2 || true
    compose run --rm --no-deps -T --entrypoint sh seed \
      -c 'df -h /fixtures; df -i /fixtures' >&2 || true
  fi
  cleanup || true
  exit "$result"
}
trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

docker build --target integration -t "$FACTORY_IMAGE" .
docker build -f tests/ci/Dockerfile -t "$FACTORY_TEST_IMAGE" .
# External to the project so down --volumes preserves compiled Go packages.
docker volume create "${GO_BUILD_CACHE_VOLUME:-briquettes-go-build-cache}" >/dev/null
compose up -d --wait --wait-timeout 180
compose run --rm -T tests | sed -E '/^(ok|\?)[[:space:]]/d'
