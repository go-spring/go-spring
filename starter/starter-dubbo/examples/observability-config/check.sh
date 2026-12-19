#!/usr/bin/env bash
#
# Smoke test for starter-dubbo's observability example. Runs the example, which
# dials its server directly (no registry), asserts the RPC counters on the
# Prometheus endpoint, and flushes the trace exporter before exiting non-zero
# on failure. After the graceful exit it verifies that the stdout trace output
# holds the span name and that both ports were released. No external service
# is needed.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 40

# A zero exit only means the process shut down gracefully; the example prints
# the marker after every in-process assertion, so check.sh also proves they all
# ran.
if ! grep -q "SMOKE OK" "${SMOKE_OUT}"; then
    echo "ERROR: the example exited before reaching its final assertion" >&2
    exit 1
fi

# The stdout trace exporter prints one span per exported span. Both the client
# and the server filter name their span after the RPC method.
if ! grep -q '"Name": "Greet"' "${SMOKE_OUT}"; then
    echo "ERROR: the stdout trace exporter did not write a Greet span" >&2
    exit 1
fi
echo "== trace output holds the Greet span =="

# smoke.Main turns the SIGTERM the example sends itself into a graceful shutdown
# and a zero exit; the process is gone by now, so neither the dubbo server nor
# the metrics exporter may still accept connections.
for port in 20010 9091; do
    if (exec 3<>"/dev/tcp/127.0.0.1/${port}") 2>/dev/null; then
        exec 3>&- 3<&- 2>/dev/null || true
        echo "ERROR: port ${port} still accepts connections after shutdown" >&2
        exit 1
    fi
    echo "== port ${port} released =="
done
echo "== OK =="
