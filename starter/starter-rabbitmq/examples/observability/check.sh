#!/usr/bin/env bash
#
# Smoke test for starter-rabbitmq's observability example.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d rabbitmq
smoke_wait_healthy starter-rabbitmq-observability 120
sleep 3
smoke_run_go_example 40
grep -q '"SpanContext"' "${SMOKE_OUT}" || { echo "ERROR: no trace span exported to stdout" >&2; exit 1; }
grep -q "health: actuator probes UP" "${SMOKE_OUT}" || { echo "ERROR: expected health marker not found" >&2; exit 1; }
echo "== OK =="
