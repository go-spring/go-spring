#!/usr/bin/env bash
#
# Smoke test for starter-asynq's governance example. Brings up a local Redis
# via docker compose, runs the example and verifies timeout/retry, breaker and
# rate-limit rules take effect and follow live edits of their rule files.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p gs-asynq-governance
compose up -d redis

# Wait for Redis to answer PING (up to 30s).
for _ in $(seq 1 30); do
    if docker exec asynq-governance-redis redis-cli ping 2>/dev/null | grep -q PONG; then
        break
    fi
    sleep 1
done

smoke_run_go_example 60
grep -q "asynq governance OK" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
echo "== OK =="
exit 0
