#!/usr/bin/env bash
#
# Smoke test for starter-rabbitmq. Brings up RabbitMQ via docker compose, runs
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d rabbitmq
smoke_wait_healthy starter-rabbitmq 120
sleep 3
smoke_run_go_example 40
echo "== OK =="
