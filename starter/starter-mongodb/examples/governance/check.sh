#!/usr/bin/env bash
#
# Smoke test for starter-mongodb's governance example. Brings up MongoDB via
# docker compose, runs the example and verifies timeout/retry, breaker and
# rate-limit rules take effect and follow live edits of their rule files.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d mongodb
smoke_wait_healthy starter-mongodb-governance 60
smoke_run_go_example 60
echo "== OK =="
exit 0
