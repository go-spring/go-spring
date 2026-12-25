#!/usr/bin/env bash
#
# Smoke test for starter-nats. Brings up NATS via docker compose, runs the
# base profile, then adds Jaeger and runs the "otel" profile.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker --profile otel
compose up -d nats
smoke_wait_tcp 127.0.0.1 4222 60
sleep 2
smoke_run_go_example 40
compose up -d jaeger
smoke_wait_tcp 127.0.0.1 16686
GS_SPRING_PROFILES_ACTIVE=otel smoke_run_go_example 40
echo "== OK =="
