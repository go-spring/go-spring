#!/usr/bin/env bash
#
# Smoke test for starter-mongodb. Brings up MongoDB via docker compose and runs
# the CRUD example.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d mongodb
smoke_wait_healthy starter-mongodb 60
smoke_run_go_example 30
echo "== OK =="
exit 0
