#!/usr/bin/env bash
#
# Smoke test for starter-cassandra's governance example. Brings up Cassandra
# via docker compose (unique container name), runs the example and verifies
# timeout/retry, breaker and rate-limit rules take effect and follow live edits
# of their rule files.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p gs-cassandra-governance
compose up -d

# Wait for CQL readiness by asking cqlsh inside the container (up to 240s).
cass_ready=false
echo "== waiting for the service to be ready =="
for _ in $(seq 1 120); do
    if docker exec cassandra-governance cqlsh -e "DESCRIBE CLUSTER" >/dev/null 2>&1; then
        cass_ready=true
        break
    fi
    sleep 2
done
if [ "${cass_ready}" != true ]; then
    echo "ERROR: cassandra CQL not ready in 240s"
    docker logs cassandra-governance >&2 2>&1 | tail -20 || true
    exit 1
fi

smoke_run_go_example 90
echo "== OK =="
exit 0
