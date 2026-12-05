#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker --profile otel
compose up -d redis
smoke_wait_tcp 127.0.0.1 6379
smoke_run_go_example 30
grep -q "starter-lock-redis smoke test passed" "${SMOKE_OUT}" || { echo "ERROR: expected success marker not found" >&2; exit 1; }
compose up -d jaeger
smoke_wait_tcp 127.0.0.1 16686
GS_SPRING_PROFILES_ACTIVE=otel smoke_run_go_example 30
echo "== OK =="
