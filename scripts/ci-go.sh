#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

case "${1:-run}" in
  run) go vet ./...; go test ./...; go test -race ./... ;;
  test) go test ./... ;;
  race) go test -race ./... ;;
  vet) go vet ./... ;;
  *) echo 'Usage: ci-go.sh [run|test|race|vet]' >&2; exit 1 ;;
esac
