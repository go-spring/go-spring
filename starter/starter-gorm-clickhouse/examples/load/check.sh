#!/usr/bin/env bash
# Load test for starter-gorm-clickhouse. Spins up ClickHouse via docker-compose,
# runs the example-load binary against it, and lets it self-exit after the load
# window. Toggle fault.* in conf/app.properties to inject failures.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d
# ClickHouse native TCP is 9000 (the gorm driver dials this, not 8123), but
# the port opens before the server authenticates, so wait for the health check.
smoke_wait_healthy starter-gorm-clickhouse-load
smoke_run_go_example 60
echo "== OK =="
exit 0
