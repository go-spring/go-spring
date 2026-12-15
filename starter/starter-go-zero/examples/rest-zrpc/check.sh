#!/usr/bin/env bash
#
# Smoke test for running starter-go-zero/rest and starter-go-zero/zrpc together
# in one Go-Spring process. Self-asserts both HTTP and gRPC endpoints plus
# shared bean state, then verifies SIGTERM closes both ports cleanly.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 40

if ! grep -q "SMOKE OK" "${SMOKE_OUT}"; then
    echo "ERROR: the example exited before reaching its final assertion" >&2
    exit 1
fi

echo "== graceful shutdown on 127.0.0.1:8888 and 127.0.0.1:8081 =="
"${SMOKE_BIN}" -manual >/dev/null 2>&1 &
pid=$!
smoke_wait_tcp 127.0.0.1 8888 20
smoke_wait_tcp 127.0.0.1 8081 20
kill -TERM "${pid}"

for port in 8888 8081; do
    closed=0
    for _ in $(seq 1 50); do
        if ! (exec 3<>"/dev/tcp/127.0.0.1/${port}") 2>/dev/null; then
            closed=1
            break
        fi
        sleep 0.1
    done
    if [ "${closed}" -ne 1 ]; then
        echo "ERROR: 127.0.0.1:${port} still accepting after SIGTERM" >&2
        kill -9 "${pid}" 2>/dev/null || true
        exit 1
    fi
done

if ! wait "${pid}"; then
    echo "ERROR: graceful stop exited non-zero" >&2
    exit 1
fi
echo "== ports 8888 and 8081 closed, process exited 0 =="
echo "== OK =="
