#!/usr/bin/env bash
#
# Smoke test for the tracing example: starts Jaeger, runs the example — which
# makes two traced calls and reads its own trace back from Jaeger — and checks
# it found what it expected. Skipped gracefully without docker.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p starter-trpc-tracing -f docker-compose.yml

compose up -d
smoke_wait_tcp 127.0.0.1 16686 60

rc=0
smoke_run_go_example 40 || rc=$?
if ! grep -q "^jaeger: a trace holds" "${SMOKE_OUT}"; then
    echo "FAIL: the example did not find its trace in Jaeger" >&2
    exit 1
fi
if [ "${rc}" -ne 0 ]; then
    echo "== FAILED ==" >&2
    exit "${rc}"
fi
compose down -v >/dev/null 2>&1 || true
echo "== OK =="
