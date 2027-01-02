#!/usr/bin/env bash
#
# Smoke test for starter-nats. Brings up NATS via docker compose and runs the example's self-asserting smoke test.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d nats
smoke_wait_http "http://127.0.0.1:8222/healthz?js-enabled=true" 60
sleep 2
smoke_run_go_example 40
echo "== OK =="
