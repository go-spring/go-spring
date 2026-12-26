#!/usr/bin/env bash
#
# Smoke test for starter-kitex examples/observability. Runs the example, which
# calls the service and asserts Prometheus metrics; check.sh also asserts the
# stdout-exported server span and the access log line.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 90
grep -q 'echo.EchoService/Echo' "${SMOKE_OUT}" || { echo "ERROR: no server span exported to stdout" >&2; exit 1; }
grep -q '_app_kitex_access' "${SMOKE_OUT}" || { echo "ERROR: no access log line in output" >&2; exit 1; }
echo "== OK =="
