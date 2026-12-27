#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
CGO_ENABLED=1 smoke_run_go_example 30
grep -q "SMOKE OK" "${SMOKE_OUT}" || { echo "ERROR: expected success marker not found in output" >&2; exit 1; }
grep -q '"SpanContext"' "${SMOKE_OUT}" || { echo "ERROR: no trace span exported to stdout" >&2; exit 1; }
grep -qE '\|\|msg=' "${SMOKE_OUT}" || { echo "ERROR: no log line in output" >&2; exit 1; }
if (exec 3<>"/dev/tcp/127.0.0.1/9370") 2>/dev/null; then
    echo "ERROR: port 9370 still accepts connections after shutdown" >&2
    exit 1
fi
echo "== port 9370 released =="
echo "== OK =="
