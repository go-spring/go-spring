#!/usr/bin/env bash
#
# Smoke test for starter-rabbitmq. Brings up RabbitMQ via docker compose, runs
# the base profile, then adds Jaeger and runs the "otel" profile.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker --profile otel
compose up -d rabbitmq
smoke_wait_tcp 127.0.0.1 5672 60
sleep 3
smoke_run_go_example 40
compose up -d jaeger
smoke_wait_tcp 127.0.0.1 16686
GS_SPRING_PROFILES_ACTIVE=otel smoke_run_go_example 40
echo "== OK =="
