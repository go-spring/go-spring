#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 60
grep -q '"SpanContext"' "${SMOKE_OUT}" || { echo "ERROR: no trace span exported to stdout" >&2; exit 1; }
grep -qE '_app_[a-z0-9_]+_access|init http client success' "${SMOKE_OUT}" || { echo "ERROR: no component log line in output" >&2; exit 1; }
grep -q "trace propagation OK:" "${SMOKE_OUT}" || { echo "ERROR: expected trace propagation marker not found in output" >&2; exit 1; }
echo "== OK =="
