#!/usr/bin/env bash
#
# Smoke test for starter-gateway: runs the example (which self-asserts routing,
# filters, 404, health and M/T/L signals) and exits non-zero on failure.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 30
grep -q '"SpanContext"' "${SMOKE_OUT}" || { echo "ERROR: no trace span exported to stdout" >&2; exit 1; }
grep -qE '_app_[a-z0-9_]+_access' "${SMOKE_OUT}" || { echo "ERROR: no access log line in output" >&2; exit 1; }
echo "== OK =="
