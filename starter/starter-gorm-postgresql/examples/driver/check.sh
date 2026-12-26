#!/usr/bin/env bash
#
# Smoke test for the starter-gorm-postgresql Driver example. Brings up
# PostgreSQL via docker compose, runs the example and checks that the
# driver's plugin changed the inserted row.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d postgres
smoke_wait_healthy starter-gorm-postgresql-driver 90
smoke_run_go_example 60
grep -q "Driver example OK:" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
echo "== OK =="
exit 0
