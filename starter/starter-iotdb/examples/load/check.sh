#!/usr/bin/env bash
#
# Load test for starter-iotdb. Spins up IoTDB via docker compose, runs the
# example against it, and lets it self-exit after the load window.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p gs-iotdb-load
compose up -d

smoke_wait_healthy iotdb-load 240
smoke_run_go_example 60
echo "== OK =="
exit 0
