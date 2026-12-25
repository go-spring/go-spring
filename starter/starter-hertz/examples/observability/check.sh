#!/usr/bin/env bash
#
# Smoke test for the starter-hertz observability example. Runs the example, which
# asserts trace propagation and the Prometheus metrics and exits non-zero on
# failure, then requires the exported span in its output and verifies that both
# ports were released after the graceful exit. No collector or docker is
# needed: traces go to stdout and /metrics is scraped in the process.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 40

# A zero exit only means the process shut down gracefully; the example prints
# the marker after every assertion, so check.sh also proves they all ran.
if ! grep -q "SMOKE OK" "${SMOKE_OUT}"; then
    echo "ERROR: the example exited before reaching its final assertion" >&2
    exit 1
fi

# The trace exporter writes one JSON span per line to stdout. The example made
# four requests, so four server spans must have been exported, and the first
# one continued the caller's trace (a non-zero parent trace id).
spans="$(grep -c '^{"Name":"GET /api/greet","SpanContext":' "${SMOKE_OUT}" || true)"
if [ "${spans}" -lt 4 ]; then
    echo "ERROR: expected at least 4 exported server spans, found ${spans}" >&2
    exit 1
fi
if ! grep -q '^{"Name":"GET /api/greet","SpanContext":{[^}]*},"Parent":{"TraceID":"[0-9a-f]\{32\}","SpanID":"[0-9a-f]\{16\}"' "${SMOKE_OUT}"; then
    echo "ERROR: no exported server span carries the caller's trace as its parent" >&2
    exit 1
fi
echo "== ${spans} server spans exported =="

# smoke.Main turns the SIGTERM the example sends itself into a graceful shutdown
# and a zero exit; the process is gone by now, so the listening ports may no
# longer accept connections.
for port in 8055 9985; do
    if (exec 3<>"/dev/tcp/127.0.0.1/${port}") 2>/dev/null; then
        exec 3>&- 3<&- 2>/dev/null || true
        echo "ERROR: port ${port} still accepts connections after shutdown" >&2
        exit 1
    fi
    echo "== port ${port} released =="
done
echo "== OK =="
