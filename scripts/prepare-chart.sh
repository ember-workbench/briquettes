#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

case "${1:-sync}" in
  sync|--check) ;;
  *) echo 'Usage: prepare-chart.sh [--check]' >&2; exit 1 ;;
esac

source_dir=config/agents
target_dir=charts/briquettes/files/agents
if [[ "${1:-sync}" != --check ]]; then mkdir -p "$target_dir"; fi
for asset in foreman.md spec.md implement.md review.md LICENSE.warp; do
  if [[ "${1:-sync}" == --check ]]; then
    cmp "$source_dir/$asset" "$target_dir/$asset"
  else
    cp "$source_dir/$asset" "$target_dir/$asset"
  fi
done
