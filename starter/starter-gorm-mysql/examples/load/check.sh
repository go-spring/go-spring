#!/usr/bin/env bash
# Load test for starter-gorm-mysql. Spins up MySQL via docker-compose, runs the
# example-load binary against it, and lets it self-exit after the load window.
# Toggle fault.* in conf/app.properties to inject failures.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d
# MySQL accepts TCP during its init phase (temporary server, root password not
# yet applied), so wait for the health check rather than the port.
smoke_wait_healthy starter-gorm-mysql-load
smoke_run_go_example 60
echo "== OK =="
exit 0
