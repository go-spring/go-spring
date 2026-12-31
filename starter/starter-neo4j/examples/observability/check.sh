#!/usr/bin/env bash
#
# Smoke test for starter-neo4j's observability example. Brings up Neo4j via
# docker compose and asserts metrics, traces and logs.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d neo4j

# Wait for Neo4j to pass its health check, which runs a query (up to 120s).
smoke_wait_healthy starter-neo4j-observability 120

# The Bolt port opens before the database is ready to serve queries.
sleep 10

smoke_run_go_example 60
grep -q '"SpanContext"' "${SMOKE_OUT}" || { echo "ERROR: no trace span exported to stdout" >&2; exit 1; }
grep -qE '_app_[a-z0-9_]+_access' "${SMOKE_OUT}" || { echo "ERROR: no access log line in output" >&2; exit 1; }
grep -q "observability OK:" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
echo "== OK =="
exit 0
