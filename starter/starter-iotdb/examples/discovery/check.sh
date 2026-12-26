#!/usr/bin/env bash
#
# Smoke test for starter-iotdb's discovery example. Brings up IoTDB via docker
# compose, runs the example and verifies the client resolved its endpoints
# through the discovery backend.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p gs-iotdb-discovery
compose up -d

smoke_wait_healthy iotdb-discovery 240
smoke_run_go_example 60
grep -q "discovery: iotdb resolved via backend" "${SMOKE_OUT}" || {
    echo "ERROR: expected discovery success marker not found in output" >&2
    exit 1
}
echo "== OK =="
exit 0
