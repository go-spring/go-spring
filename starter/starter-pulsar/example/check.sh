#!/usr/bin/env bash
#
# Smoke test for starter-pulsar. Brings up Pulsar via docker compose, runs the
# base profile, then adds Jaeger and runs the "otel" profile.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker --profile otel
compose up -d pulsar

# Wait for Pulsar to accept connections (up to 90s; standalone boot is slow).
smoke_wait_tcp 127.0.0.1 6650 90
for _ in $(seq 1 60); do
    if curl -fsS http://127.0.0.1:8080/admin/v2/brokers/health 2>/dev/null | grep -qi ok; then
        break
    fi
    sleep 1
done

smoke_run_go_example 60
compose up -d jaeger
smoke_wait_tcp 127.0.0.1 16686
GS_SPRING_PROFILES_ACTIVE=otel smoke_run_go_example 60
echo "== OK =="
