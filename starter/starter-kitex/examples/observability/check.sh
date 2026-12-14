#!/usr/bin/env bash
#
# Smoke test for starter-kitex examples/observability. Starts Jaeger, then runs
# the example, which calls the service, reads the Prometheus metrics endpoint
# back and reads its own trace out of Jaeger, exiting non-zero on failure.
# Needs docker; skipped gracefully without it.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p starter-kitex-observability -f docker-compose.yml

compose up -d jaeger
smoke_wait_tcp 127.0.0.1 16686 60

smoke_run_go_example 90

if ! grep -q "SMOKE OK" "${SMOKE_OUT}"; then
    echo "ERROR: the example exited before reaching its final assertion" >&2
    exit 1
fi
echo "== OK =="
