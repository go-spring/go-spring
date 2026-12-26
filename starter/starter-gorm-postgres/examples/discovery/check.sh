#!/usr/bin/env bash
#
# Smoke test for starter-gorm-postgres's discovery example. Brings up PostgreSQL
# via docker compose, runs the example and verifies that the client follows a
# service-discovery address republish at runtime.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d postgres
smoke_wait_healthy starter-gorm-postgres-discovery 90
smoke_run_go_example 60
echo "== OK =="
exit 0
