#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 30
grep -q '"SpanContext"' "${SMOKE_OUT}" || { echo "ERROR: no trace span exported to stdout" >&2; exit 1; }
grep -q "observability OK:" "${SMOKE_OUT}" || { echo "ERROR: expected observability marker not found in output" >&2; exit 1; }
grep -q "observability: metrics (go_goroutine_count)" "${SMOKE_OUT}" || { echo "ERROR: metrics check not reported" >&2; exit 1; }
echo "== OK =="
