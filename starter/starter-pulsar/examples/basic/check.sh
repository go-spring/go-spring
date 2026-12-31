#!/usr/bin/env bash
#
# Smoke test for starter-pulsar. Brings up Pulsar via docker compose and asserts metrics, traces and logs.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d pulsar

# Wait for the broker to report itself healthy (up to 150s; standalone boot is
# slow). A healthy broker serves the binary protocol on 6650 as well.
smoke_wait_http http://127.0.0.1:8080/admin/v2/brokers/health 150 ok

smoke_run_go_example 60
echo "== OK =="
