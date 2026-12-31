#!/usr/bin/env bash
#
# Smoke test for starter-session-redis. Brings up a local Redis via docker
# compose, runs the example (which self-asserts and exits non-zero on
# failure), then tears the container down. Skipped gracefully when docker is
# unavailable.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d
smoke_wait_healthy starter-session-redis 30
smoke_run_go_example 30
grep -q "starter-session-redis smoke test passed" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
