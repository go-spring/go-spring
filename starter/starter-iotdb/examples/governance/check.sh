#!/usr/bin/env bash
#
# Smoke test for starter-iotdb's governance example. Brings up IoTDB via
# docker compose (unique container names), runs the example and verifies
# timeout, breaker and rate-limit rules take effect and follow live edits of
# their rule files.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p gs-iotdb-governance
compose up -d

# The RPC port accepts connections before the DataNode is ready to serve. The
# compose healthcheck gates on the DataNode's own setup line, which is the
# readiness signal the server emits.
smoke_wait_healthy iotdb-governance 240

smoke_run_go_example 120
grep -q "resilience.error_type=call_timeout" "${SMOKE_OUT}" || {
    echo "ERROR: no governance call_timeout classification in output" >&2
    exit 1
}
echo "== OK =="
exit 0
