#!/usr/bin/env bash
# Load test for starter-mongodb. Spins up MongoDB via docker-compose, runs the
# example-load binary against it, and lets it self-exit after the load window.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d
smoke_wait_healthy starter-mongodb-load 60
smoke_run_go_example 60
echo "== OK =="
exit 0
