#!/usr/bin/env bash
#
# Smoke test for the starter-gin middleware example. Runs the example, which
# asserts its middleware chain and exits non-zero on failure, then verifies
# that the port was released after the graceful exit. No external service is
# needed.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 30

# A zero exit only means the process shut down gracefully; the example prints
# the marker after every assertion, so check.sh also proves they all ran.
if ! grep -q "SMOKE OK" "${SMOKE_OUT}"; then
    echo "ERROR: the example exited before reaching its final assertion" >&2
    exit 1
fi

# The access log is part of what the example shows: prove the lines were
# written, including the 500 the recovered panic produced.
if ! grep -q "access method=GET path=/api/panic status=500" "${SMOKE_OUT}"; then
    echo "ERROR: no access-log line for the recovered panic" >&2
    exit 1
fi
echo "== access log =="

# smoke.Main turns the SIGTERM the example sends itself into a graceful shutdown
# and a zero exit; the process is gone by now, so the listening port may no
# longer accept connections.
for port in 8051; do
    if (exec 3<>"/dev/tcp/127.0.0.1/${port}") 2>/dev/null; then
        exec 3>&- 3<&- 2>/dev/null || true
        echo "ERROR: port ${port} still accepts connections after shutdown" >&2
        exit 1
    fi
    echo "== port ${port} released =="
done
echo "== OK =="
