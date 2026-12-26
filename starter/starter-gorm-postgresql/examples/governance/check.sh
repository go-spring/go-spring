#!/usr/bin/env bash
#
# Smoke test for starter-gorm-postgresql's governance example. Brings up
# PostgreSQL via docker compose, runs the example and verifies timeout/retry,
# breaker and rate-limit rules take effect and follow live edits of their rule
# files.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d postgres
smoke_wait_healthy starter-gorm-postgresql-governance 90
smoke_run_go_example 60
echo "== OK =="
exit 0
