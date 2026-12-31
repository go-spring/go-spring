#!/usr/bin/env bash
# Load test for starter-gorm-sqlserver. Spins up SQL Server via docker-compose,
# runs the example-load binary against it, and lets it self-exit after the load
# window.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d
# The published port can accept connections before SQL Server is ready to serve
# them, so wait for the health check rather than the port, as the other
# examples in this family do.
smoke_wait_healthy starter-gorm-sqlserver-load 120
smoke_run_go_example 90
echo "== OK =="
exit 0
