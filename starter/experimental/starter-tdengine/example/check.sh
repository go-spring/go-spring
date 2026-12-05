#!/usr/bin/env bash
#
# Smoke test for starter-tdengine. Brings up a local TDengine 3.3 via docker
# compose, runs the example (which self-asserts a create/write/read round trip
# and exits non-zero on failure), then tears the container down. Skipped
# gracefully when docker is unavailable.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p gs-tdengine-example
compose up -d

# Wait for taosAdapter's websocket port (up to 90s; the image boots several
# services).
smoke_wait_tcp 127.0.0.1 6041 90
# Give taosAdapter a moment to finish registering its action handlers after
# the port opens.
sleep 5

smoke_run_go_example 90
grep -q "TDengine round trip OK:" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
echo "== OK =="
exit 0
