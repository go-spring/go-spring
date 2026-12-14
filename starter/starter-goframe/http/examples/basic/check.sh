#!/usr/bin/env bash
#
# Smoke test for starter-goframe/http basic. The example self-asserts its
# routes with a real HTTP client and exits non-zero on failure. It then runs
# the binary once more in manual mode and proves SIGTERM is a graceful stop:
# the process exits 0 and the listener stops accepting. No external service is
# needed.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 40

if ! grep -q "SMOKE OK" "${SMOKE_OUT}"; then
    echo "ERROR: the example exited before reaching its final assertion" >&2
    exit 1
fi

# graceful_stop HOST PORT — start the already-built binary in manual mode,
# wait for the listener, send SIGTERM, and require both a zero exit and a
# closed port.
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

graceful_stop 127.0.0.1 18080
echo "== OK =="
