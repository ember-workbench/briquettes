#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
export HELM_BIN="${HELM_BIN:-helm}"
command -v "$HELM_BIN" >/dev/null
bash scripts/prepare-chart.sh
"$HELM_BIN" lint --strict charts/briquettes -f charts/testdata/direct.yaml
"$HELM_BIN" lint --strict charts/briquettes -f charts/testdata/direct.yaml -f charts/testdata/gateway.yaml
case "${1:-run}" in
  run) go test ./charts -count=1 ;;
  --lint-only) ;;
  *) echo 'Usage: ci-helm.sh [--lint-only]' >&2; exit 1 ;;
esac
