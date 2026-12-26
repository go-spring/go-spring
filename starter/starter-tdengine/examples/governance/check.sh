#!/usr/bin/env bash
#
# Smoke test for starter-tdengine's governance example. Brings up TDengine via
# docker compose (unique container names), runs the example and verifies
# timeout/retry, breaker and rate-limit rules take effect and follow live edits
# of their rule files.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p gs-tdengine-governance
compose up -d

# Wait for taosAdapter's websocket port (up to 90s; the image boots several
# services).
smoke_wait_tcp 127.0.0.1 16042 90
# Give taosAdapter a moment to finish registering its action handlers after
# the port opens.
sleep 5

smoke_run_go_example 90
grep -q "resilience.error_type=call_timeout" "${SMOKE_OUT}" || {
    echo "ERROR: no governance call_timeout classification in output" >&2
    exit 1
}
echo "== OK =="
exit 0
