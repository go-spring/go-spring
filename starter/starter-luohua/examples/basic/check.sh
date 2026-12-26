#!/usr/bin/env bash
#
# Smoke test for the starter-luohua basic example. Runs the example's unit
# tests, then the example itself, which walks its own routes over HTTP and
# exits non-zero on failure, and verifies that the port was released after the
# graceful exit. No external service is needed.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"

# 1. Unit tests: the security adapter against a hand-built router.
echo "== unit tests =="
go test ./...

# 2. The example over real HTTP.
smoke_run_go_example 30

# smoke.Run turns the SIGTERM the example sends itself into a graceful shutdown
# and a zero exit; the process is gone by now, so the listening port may no
# longer accept connections.
for port in 18080; do
    if (exec 3<>"/dev/tcp/127.0.0.1/${port}") 2>/dev/null; then
        exec 3>&- 3<&- 2>/dev/null || true
        echo "ERROR: port ${port} still accepts connections after shutdown" >&2
        exit 1
    fi
    echo "== port ${port} released =="
done
echo "== OK =="
