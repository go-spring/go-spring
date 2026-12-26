#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
CGO_ENABLED=1 smoke_run_go_example 30
grep -q '"SpanContext"' "${SMOKE_OUT}" || { echo "ERROR: no trace span exported to stdout" >&2; exit 1; }
grep -qE '\|\|msg=' "${SMOKE_OUT}" || { echo "ERROR: no log line in output" >&2; exit 1; }
echo "== OK =="
