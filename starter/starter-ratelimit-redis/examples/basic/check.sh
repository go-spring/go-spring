#!/usr/bin/env bash
#
# Smoke test for starter-ratelimit-redis. Brings up a local Redis via docker
# compose (isolated project name so concurrent runs never collide), runs the
# example (which self-asserts and exits non-zero on failure), then tears the
# container down. Skipped gracefully when docker is unavailable.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p starter-ratelimit-redis
compose up -d
smoke_wait_healthy starter-ratelimit-redis 30
# gs.Run may exit 0 even when startup failed, so the marker is the real verdict.
smoke_run_go_example 60
grep -q "starter-ratelimit-redis smoke test passed" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
