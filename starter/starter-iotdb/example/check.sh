#!/usr/bin/env bash
#
# Smoke test for starter-iotdb. Starts a local IoTDB 2.0.10 standalone, runs the
# example (which creates one table-model and one tree-model instance, writes and
# reads both, and exits non-zero on failure), then tears the container down.
# Skipped gracefully when docker is unavailable.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p gs-iotdb-example
compose up -d

# The RPC port accepts connections before the DataNode is ready to serve. The
# compose healthcheck gates on the DataNode's own setup line, which is the
# readiness signal the server emits.
smoke_wait_healthy iotdb-example 240

smoke_run_go_example 120
grep -q "IoTDB round trip OK:" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
echo "== OK =="
exit 0
