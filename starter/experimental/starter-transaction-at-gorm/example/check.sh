#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker --profile otel
CGO_ENABLED=1 smoke_run_go_example 30
compose up -d jaeger
smoke_wait_tcp 127.0.0.1 16686
CGO_ENABLED=1 GS_SPRING_PROFILES_ACTIVE=otel smoke_run_go_example 30
echo "== OK =="
