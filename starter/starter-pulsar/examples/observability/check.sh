#!/usr/bin/env bash
#
# Smoke test for starter-pulsar's observability example.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d pulsar
smoke_wait_tcp 127.0.0.1 6650 90
smoke_wait_http http://127.0.0.1:8080/admin/v2/brokers/health 60 ok
smoke_run_go_example 60
grep -q '"SpanContext"' "${SMOKE_OUT}" || { echo "ERROR: no trace span exported to stdout" >&2; exit 1; }
grep -q "health: actuator probes UP" "${SMOKE_OUT}" || { echo "ERROR: expected health marker not found" >&2; exit 1; }
echo "== OK =="
