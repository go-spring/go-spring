#!/usr/bin/env bash
# Load test for starter-redigo. Spins up Redis via docker-compose, runs the
# example-load binary against it, and lets the process self-exit after the load
# window. The binary prints throughput / latency percentiles / error breakdown.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d
smoke_wait_healthy starter-redigo-load 30
smoke_run_go_example 60
echo "== OK =="
exit 0
