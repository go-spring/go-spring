#!/usr/bin/env bash
#
# Smoke test for starter-redigo. Brings up a local Redis via docker compose and
# runs the basic example (SET/GET, INCR, expiry and chunked pipeline).
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d redis
smoke_wait_healthy starter-redigo 30
smoke_run_go_example 30
echo "== OK =="
exit 0
