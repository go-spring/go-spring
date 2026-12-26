#!/usr/bin/env bash
#
# Smoke test for starter-gorm-mysql. Brings up MySQL via docker compose, runs
# the basic example and verifies CRUD and transactions.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d mysql
smoke_wait_healthy starter-gorm-mysql 90
smoke_run_go_example 60
echo "== OK =="
exit 0
