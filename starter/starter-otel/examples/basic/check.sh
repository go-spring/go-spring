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
echo "== OK =="
exit 0
