#!/usr/bin/env bash
#
# Smoke test for starter-trpc. Runs the example, which self-asserts a
# real tRPC call and exits non-zero on failure. No external service is
# needed.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 40
grep -qE '\|\|msg=|\[INFO\]|\[DEBUG\]' "${SMOKE_OUT}" || { echo "ERROR: no log line in output" >&2; exit 1; }
echo "== OK =="
