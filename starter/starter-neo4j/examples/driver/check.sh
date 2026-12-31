#!/usr/bin/env bash
#
# Smoke test for starter-neo4j's driver example. Brings up Neo4j via docker
# compose, runs the example and verifies the custom Driver bean built the
# client.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d neo4j

# Wait for Neo4j to pass its health check, which runs a query (up to 120s).
smoke_wait_healthy starter-neo4j-driver 120

# The Bolt port opens before the database is ready to serve queries.
sleep 10

smoke_run_go_example 60
grep -q "AnotherNeo4jDriver::CreateClient" "${SMOKE_OUT}" || {
    echo "ERROR: custom Driver was not invoked" >&2
    exit 1
}
grep -q "Driver example OK:" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
echo "== OK =="
exit 0
