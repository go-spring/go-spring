#!/usr/bin/env bash
#
# Smoke test for starter-mongodb's observability example. Brings up MongoDB via
# docker compose, runs the example and asserts metrics, traces and logs.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d mongodb
smoke_wait_healthy starter-mongodb-observability 60
smoke_run_go_example 30
grep -q '"SpanContext"' "${SMOKE_OUT}" || { echo "ERROR: no trace span exported to stdout" >&2; exit 1; }
grep -qE '_app_[a-z0-9_]+_access' "${SMOKE_OUT}" || { echo "ERROR: no access log line in output" >&2; exit 1; }
grep -q "observability OK:" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
echo "== OK =="
exit 0
