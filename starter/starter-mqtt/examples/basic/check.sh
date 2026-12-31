#!/usr/bin/env bash
#
# Smoke test for starter-mqtt. Brings up Mosquitto via docker compose, runs
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d mqtt
smoke_wait_healthy starter-mqtt 60
sleep 2
smoke_run_go_example 40
echo "== OK =="
