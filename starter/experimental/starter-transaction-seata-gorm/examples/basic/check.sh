#!/usr/bin/env bash
#
# Smoke test for starter-transaction-seata-gorm. Brings up MySQL and a
# seata-server (the TC) via docker compose, runs the example — which drives
# AT commit/rollback and TCC confirm/cancel against the real TC, self-asserts
# the outcomes, prints "== SEATA SMOKE OK ==" and exits — then tears the
# containers down. Skipped gracefully when docker is unavailable.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d

# Wait for MySQL to report healthy (first-run init is slow).
smoke_wait_healthy starter-seata-mysql

# Wait for the TC's RPC port to accept connections; it starts after MySQL
# (depends_on) and takes a JVM's worth of time.
echo "== waiting for seata-server =="
for _ in $(seq 1 60); do
    if docker exec starter-seata-server sh -c 'exec 3<>/dev/tcp/127.0.0.1/8091' 2>/dev/null; then
        break
    fi
    sleep 2
done

echo "== example boot =="
go run . &
pid=$!
( sleep 120; kill -9 "${pid}" 2>/dev/null ) &
watchdog=$!
rc=0
wait "${pid}" 2>/dev/null || rc=$?
kill "${watchdog}" 2>/dev/null || true
wait "${watchdog}" 2>/dev/null || true
if [ "${rc}" -ne 0 ]; then
    echo "== FAILED ==" >&2
    compose logs seata 2>/dev/null | tail -40 >&2 || true
    exit "${rc}"
fi
echo "== OK =="
exit 0
