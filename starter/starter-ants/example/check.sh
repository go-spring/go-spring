#!/usr/bin/env bash
#
# Smoke test for starter-ants. ants is a purely in-process goroutine pool with
# no external service, so this runs the example and verifies its self-asserted
# output markers.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 30
grep -q "Nonblocking pool correctly rejected submit" "${SMOKE_OUT}"
grep -q "Panic handler fired: 1 times" "${SMOKE_OUT}"
grep -q "PoolObserver observed CPU tasks: 101" "${SMOKE_OUT}"
echo "== OK =="
exit 0
