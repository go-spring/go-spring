#!/usr/bin/env bash
#
# Smoke test for the starter-hertz tls example. Runs the example, which asserts
# its mutual-TLS server from three clients and exits non-zero on failure, then
# verifies that the port was released after the graceful exit. No external
# service is needed; the certificates are generated at startup.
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

# smoke.Main turns the SIGTERM the example sends itself into a graceful shutdown
# and a zero exit; the process is gone by now, so the listening port may no
# longer accept connections.
for port in 18445; do
    if (exec 3<>"/dev/tcp/127.0.0.1/${port}") 2>/dev/null; then
        exec 3>&- 3<&- 2>/dev/null || true
        echo "ERROR: port ${port} still accepts connections after shutdown" >&2
        exit 1
    fi
    echo "== port ${port} released =="
done
echo "== OK =="
