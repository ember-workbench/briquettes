#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

# Check transitive production imports so an indirect adapter cannot pull
# PostgreSQL, River, kagent or transport code into application code.
application_packages=(
  ./internal/{actors,agents,auth,config,conversations,delegations,jobs,repositories,sandboxes,teams,workitems}
)
dependencies=$(go list -deps "${application_packages[@]}")
if grep -E '^(github.com/(jackc/pgx|riverqueue/river|kagent-dev/kagent|a2aproject/a2a-go)|github.com/ember-workbench/briquettes/(internal/([^/]+/)*(postgres|kagent)|internal/(server|mcpserver)|pkg/briquettesapi))(/|$)' <<<"$dependencies"; then
  echo 'Application packages must use injected persistence, queue and provider interfaces and own their contract types.' >&2
  exit 1
fi

case "${1:-run}" in
  run)
    go fix -embedlit -diff -tags=integration ./...
    go test -vet=all -race -count=1 -tags=integration ./...
    ;;
  test) go test ./... ;;
  race) go test -race ./... ;;
  vet) go vet ./... ;;
  *) echo 'Usage: ci-go.sh [run|test|race|vet]' >&2; exit 1 ;;
esac
