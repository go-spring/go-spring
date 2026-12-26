#!/usr/bin/env bash
#
# Smoke test for starter-iotdb's driver example. Brings up IoTDB via docker
# compose, runs the example and verifies the custom Driver bean built the client.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p gs-iotdb-driver
compose up -d

smoke_wait_healthy iotdb-driver 240
smoke_run_go_example 60
grep -q "AnotherIoTDBDriver::CreateClient" "${SMOKE_OUT}" || {
    echo "ERROR: custom Driver was not invoked" >&2
    exit 1
}
grep -q "Driver example OK:" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
echo "== OK =="
exit 0
