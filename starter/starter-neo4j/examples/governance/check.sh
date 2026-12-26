#!/usr/bin/env bash
#
# Smoke test for starter-neo4j's governance example. Brings up Neo4j via docker
# compose, runs the example and verifies timeout/retry, breaker and rate-limit
# rules take effect and follow live edits of their rule files.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d neo4j

# Wait for Neo4j to accept Bolt connections (up to 120s).
smoke_wait_tcp 127.0.0.1 7687 120

# The Bolt port opens before the database is ready to serve queries.
sleep 10

smoke_run_go_example 60
echo "== OK =="
exit 0
