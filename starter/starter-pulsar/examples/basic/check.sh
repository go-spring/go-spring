#!/usr/bin/env bash
#
# Smoke test for starter-pulsar. Brings up Pulsar via docker compose and asserts metrics, traces and logs.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d pulsar

# Wait for Pulsar to accept connections (up to 90s; standalone boot is slow).
smoke_wait_tcp 127.0.0.1 6650 90
smoke_wait_http http://127.0.0.1:8080/admin/v2/brokers/health 60 ok

smoke_run_go_example 60
echo "== OK =="
