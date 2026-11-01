#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

export GOMEMLIMIT="${GO_TEST_GOMEMLIMIT:-768MiB}"
test_timeout="${GO_TEST_TIMEOUT:-120s}"
vet_parallelism="${GO_VET_PARALLELISM:-2}"

# PostgreSQL-owning packages share a Testcontainers reaper session. Serialize
# package execution so one package cannot reap another package's live database.
run_tests() {
  go test -vet=off -failfast -p 1 -count=1 ./... -timeout "$test_timeout"
}

run_race() {
  go test -vet=off -failfast -race -p 1 -count=1 ./internal/... ./pkg/... ./cmd/... -timeout "$test_timeout"
}

run_vet() {
  go vet -p "$vet_parallelism" ./...
}

run_checks() {
  case "${1:-run}" in
    run) run_vet; run_tests; run_race ;;
    test) run_tests ;;
    race) run_race ;;
    vet) run_vet ;;
    *)
      echo 'Usage: ci-go.sh [run|test|race|vet]' >&2
      return 1
      ;;
  esac
}

# Testcontainers uses the host Docker daemon directly; no test controller image.
run_checks "${1:-run}" | sed -E '/^(ok|\?)[[:space:]]/d'
