#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
export HELM_BIN="${HELM_BIN:-helm}"
command -v "$HELM_BIN" >/dev/null
scripts/prepare-chart.sh --check
"$HELM_BIN" lint --strict charts/briquettes -f charts/testdata/direct.yaml
"$HELM_BIN" lint --strict charts/briquettes -f charts/testdata/direct.yaml -f charts/testdata/gateway.yaml
go test ./charts -count=1
