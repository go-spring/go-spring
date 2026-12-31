#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d redis
smoke_wait_healthy starter-lock-redis 30
smoke_run_go_example 30
grep -q '"SpanContext"' "${SMOKE_OUT}" || { echo "ERROR: no trace span exported to stdout" >&2; exit 1; }
grep -qE '_app_[a-z0-9_]+_access' "${SMOKE_OUT}" || { echo "ERROR: no access log line in output" >&2; exit 1; }
grep -q "starter-lock-redis smoke test passed" "${SMOKE_OUT}" || { echo "ERROR: expected success marker not found" >&2; exit 1; }
echo "== OK =="
