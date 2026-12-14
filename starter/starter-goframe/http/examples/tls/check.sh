#!/usr/bin/env bash
#
# Smoke test for starter-goframe/http TLS. The example generates its own
# certificates, self-asserts a trusted HTTPS call and rejected plaintext and
# wrong-CA clients, then exits non-zero on failure. A manual-mode rerun proves
# SIGTERM is a graceful stop and the listener is released. No external service
# is needed.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 40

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

graceful_stop 127.0.0.1 18443
echo "== OK =="
