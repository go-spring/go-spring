#!/usr/bin/env bash
#
# Smoke test for starter-redigo. Brings up a local Redis via docker compose,
# runs the example twice and tears the containers down:
#   1. base profile    — redigo features, custom Driver, discovery, governance,
#                        health and the OTel providers (no exporter)
#   2. "otel" profile  — adds the Jaeger export: traces must reach the backend
# The example self-asserts and exits non-zero on failure.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker --profile otel
compose up -d redis
smoke_wait_tcp 127.0.0.1 6379
smoke_run_go_example 30
compose up -d jaeger
smoke_wait_tcp 127.0.0.1 16686
GS_SPRING_PROFILES_ACTIVE=otel smoke_run_go_example 30
echo "== OK =="
