#!/bin/sh
# Test-created remote only: reject each job's first push, then accept retries.
read -r old new ref
job=${ref##*/}
marker=/fixtures/rejected-$job
if [ ! -f "$marker" ]; then
  printf rejected-once > "$marker"
  echo 'Injected transient push failure' >&2
  exit 1
fi
