#!/usr/bin/env bash
#
# Smoke test for starter-gorm-postgres. Brings up PostgreSQL via docker compose,
# runs the base profile, then adds Jaeger and runs the "otel" profile.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker --profile otel
compose up -d postgres

# Wait for PostgreSQL to report healthy (up to ~90s; first-run init is slow, and the
# port opens before the server can actually serve queries).
smoke_wait_healthy starter-gorm-postgres
smoke_run_go_example 60
compose up -d jaeger
smoke_wait_tcp 127.0.0.1 16686
GS_SPRING_PROFILES_ACTIVE=otel smoke_run_go_example 60
echo "== OK =="
