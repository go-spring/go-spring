#!/usr/bin/env bash
#
# Smoke test for starter-neo4j. Brings up Neo4j via docker compose, runs the
# base profile, then adds Jaeger and runs the "otel" profile.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker --profile otel
compose up -d neo4j

# Wait for Neo4j to accept Bolt connections (up to 120s).
smoke_wait_tcp 127.0.0.1 7687 120

# The Bolt port opens before the database is ready to serve queries.
sleep 10

smoke_run_go_example 60
compose up -d jaeger
smoke_wait_tcp 127.0.0.1 16686
GS_SPRING_PROFILES_ACTIVE=otel smoke_run_go_example 60
echo "== OK =="
