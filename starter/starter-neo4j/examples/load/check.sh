#!/usr/bin/env bash
# Load test for starter-neo4j. Spins up Neo4j via docker-compose, runs the
# example-load binary against it, and lets it self-exit after the load window.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d
smoke_wait_healthy starter-neo4j-load 120

# The Bolt port opens before the database is ready to serve queries.
sleep 10

smoke_run_go_example 90
echo "== OK =="
exit 0
