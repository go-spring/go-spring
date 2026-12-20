#!/usr/bin/env bash
#
# Smoke test for starter-cassandra. Brings up a local Cassandra 5 via docker
# compose, runs the example (which self-asserts a create/insert/read round
# trip and exits non-zero on failure), then tears the container down. Skipped
# gracefully when docker is unavailable.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p gs-cassandra-example
compose up -d

# Wait for CQL readiness by asking cqlsh inside the container (up to 240s;
# Cassandra boot is slow, and the CQL layer accepts queries well after the
# native port opens). The container-internal probe also avoids any host-side
# network quirks.
cass_ready=false
echo "== waiting for the service to be ready =="
for _ in $(seq 1 120); do
    if docker exec cassandra-example cqlsh -e "DESCRIBE CLUSTER" >/dev/null 2>&1; then
        cass_ready=true
        break
    fi
    sleep 2
done
if [ "${cass_ready}" != true ]; then
    echo "ERROR: cassandra CQL not ready in 240s"
    docker logs cassandra-example >&2 2>&1 | tail -20 || true
    exit 1
fi

smoke_run_go_example 90
grep -q "Cassandra round trip OK:" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
echo "== OK =="
exit 0
