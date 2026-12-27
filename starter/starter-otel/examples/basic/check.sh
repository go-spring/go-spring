#!/usr/bin/env bash
#
# Smoke test for the consolidated observability example. Runs the example,
# which self-asserts (1) trace_id/span_id log correlation and (2) that otel's
# Prometheus /metrics is served on the actuator management port (:9370), then
# exits non-zero on failure. No external services are required — tracing uses
# the stdout exporter and metrics are scraped in-process.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 60
grep -q "SMOKE OK" "${SMOKE_OUT}" || { echo "ERROR: expected success marker not found in output" >&2; exit 1; }
if (exec 3<>"/dev/tcp/127.0.0.1/9370") 2>/dev/null; then
    echo "ERROR: port 9370 still accepts connections after shutdown" >&2
    exit 1
fi
echo "== port 9370 released =="
echo "== OK =="
exit 0
