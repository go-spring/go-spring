#!/usr/bin/env bash
#
# Smoke test for starter-kratos/grpc middleware. Runs the example, which
# self-asserts with a real client and exits non-zero on failure, then proves
# the listening ports were released after the graceful exit. No external
# service is needed.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 40

if ! grep -q "SMOKE OK" "${SMOKE_OUT}"; then
    echo "ERROR: the example exited before reaching its final assertion" >&2
    exit 1
fi

for port in 18111 18112; do
    if (exec 3<>"/dev/tcp/127.0.0.1/${port}") 2>/dev/null; then
        exec 3>&- 3<&- 2>/dev/null || true
        echo "ERROR: port ${port} still accepts connections after shutdown" >&2
        exit 1
    fi
    echo "== port ${port} released =="
done
echo "== OK =="
