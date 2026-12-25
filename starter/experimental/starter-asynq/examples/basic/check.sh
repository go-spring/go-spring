#!/usr/bin/env bash
#
# Smoke test for starter-asynq. Brings up a local Redis via docker compose,
# runs the example (enqueue -> worker -> handler round trip, self-asserts and
# exits non-zero on failure), then tears the container down. Skipped
# gracefully when docker is unavailable.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p gs-asynq-example
compose up -d

# Wait for redis to answer PING (up to 30s).
echo "== waiting for the service to be ready =="
for _ in $(seq 1 30); do
    if docker exec asynq-redis redis-cli ping 2>/dev/null | grep -q PONG; then
        break
    fi
    sleep 1
done

smoke_run_go_example 60
grep -q "Asynq round trip OK:" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
echo "== OK =="
exit 0
