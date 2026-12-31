#!/usr/bin/env bash
#
# Smoke test for starter-nats's observability example.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d nats
smoke_wait_http "http://127.0.0.1:8222/healthz?js-enabled=true" 60
sleep 2
smoke_run_go_example 40
grep -q '"SpanContext"' "${SMOKE_OUT}" || { echo "ERROR: no trace span exported to stdout" >&2; exit 1; }
grep -q "health: actuator probes UP" "${SMOKE_OUT}" || { echo "ERROR: expected health marker not found" >&2; exit 1; }
echo "== OK =="
