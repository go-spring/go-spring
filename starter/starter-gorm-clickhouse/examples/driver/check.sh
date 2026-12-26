#!/usr/bin/env bash
#
# Smoke test for the starter-gorm-clickhouse Driver example. Brings up
# ClickHouse via docker compose, runs the example and checks that the
# driver's plugin changed the inserted row.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d clickhouse
smoke_wait_healthy starter-gorm-clickhouse-driver 120
smoke_run_go_example 60
grep -q "Driver example OK:" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
echo "== OK =="
exit 0
