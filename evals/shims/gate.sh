#!/usr/bin/env bash
# Machine-wide gate for heavy work.
#   bulto-heavy -x <cmd>   exclusive: benchmarks and timed runs
#   bulto-heavy <cmd>      shared: builds, tests and checks, at most $SLOTS at once
set -u
D=$HOME/.cache; LOCK=$D/bulto-heavy.lock; SLOTS=3
export BULTO_SLOT=1
if [ "${1:-}" = "-x" ]; then shift
  exec flock "$LOCK" "$@"
fi
while :; do
  for i in $(seq 1 $SLOTS); do
    exec {fd}>"$D/bulto-heavy.slot$i"
    if flock -n "$fd"; then exec flock -s "$LOCK" "$@"; fi
    exec {fd}>&-
  done
  sleep 1
done
