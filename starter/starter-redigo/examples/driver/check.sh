#!/usr/bin/env bash
#
# Smoke test for starter-redigo's driver example. Brings up a local Redis via
# docker compose, runs the example and verifies the custom Driver bean built
# the pool.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d redis
smoke_wait_healthy starter-redigo-driver 30
smoke_run_go_example 30
grep -q "AnotherRedisDriver::CreateClient" "${SMOKE_OUT}" || {
    echo "ERROR: custom Driver was not invoked" >&2
    exit 1
}
grep -q "Driver example OK:" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
echo "== OK =="
exit 0
