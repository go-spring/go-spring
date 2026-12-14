#!/usr/bin/env bash
#
# Smoke test for the etcd naming example: starts etcd, runs the example, which
# registers two gRPC instances under one service name, resolves that name, and
# asserts both instances answer and that shutdown deregisters them. The example
# self-asserts and exits non-zero on failure. A manual-mode rerun proves
# SIGTERM is a graceful stop and both ports are released. Needs docker; skips
# gracefully when docker is unavailable.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p starter-goframe-grpc-naming -f docker-compose.yml

compose up -d etcd
smoke_wait_tcp 127.0.0.1 2379
smoke_wait_healthy starter-goframe-grpc-naming-etcd 60

export ETCD_ADDR=127.0.0.1:2379
smoke_run_go_example 60

if ! grep -q "SMOKE OK" "${SMOKE_OUT}"; then
    echo "ERROR: the example exited before reaching its final assertion" >&2
    exit 1
fi

graceful_stop() {
    local host="$1" port="$2"
    echo "== graceful shutdown on ${host}:${port} =="
    "${SMOKE_BIN}" -manual >/dev/null 2>&1 &
    local pid=$!
    smoke_wait_tcp "${host}" "${port}" 20
    kill -TERM "${pid}"
    local closed=0
    for _ in $(seq 1 50); do
        if ! (exec 3<>"/dev/tcp/${host}/${port}") 2>/dev/null; then
            closed=1
            break
        fi
        sleep 0.1
    done
    if [ "${closed}" -ne 1 ]; then
        echo "ERROR: ${host}:${port} still accepting after SIGTERM" >&2
        kill -9 "${pid}" 2>/dev/null || true
        exit 1
    fi
    if ! wait "${pid}"; then
        echo "ERROR: graceful stop exited non-zero" >&2
        exit 1
    fi
    echo "== port ${port} closed, process exited 0 =="
}

graceful_stop 127.0.0.1 18101
graceful_stop 127.0.0.1 18102
echo "== OK =="
