#!/usr/bin/env bash
#
# Smoke test for the starter-gorm-clickhouse observability example. Brings up
# ClickHouse via docker compose, runs the example and checks the db operation
# metric, the GORM span (stdout) and the pool Stats assertions.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d clickhouse
smoke_wait_healthy starter-gorm-clickhouse-observability 120
smoke_run_go_example 60
grep -qE '_app_[a-z0-9_]+_access' "${SMOKE_OUT}" || {
    echo "ERROR: no access log line in output" >&2
    exit 1
}
grep -q "observability OK:" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
grep -qF '"Key":"db.system","Value":{"Type":"STRING","Value":"clickhouse"}' "${SMOKE_OUT}" || {
    echo "ERROR: expected a GORM span with db.system=clickhouse in trace output" >&2
    exit 1
}
echo "== OK =="
exit 0
