#!/usr/bin/env bash
#
# Smoke test for starter-elasticsearch. Brings up Elasticsearch via docker
# compose, runs the base profile, then adds Jaeger and runs the "otel" profile.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker --profile otel
compose up -d elasticsearch

# Wait for Elasticsearch to answer on its HTTP port (up to 120s; ES is slow to boot).
smoke_wait_http http://127.0.0.1:9200 120

smoke_run_go_example 60
compose up -d jaeger
smoke_wait_tcp 127.0.0.1 16686
GS_SPRING_PROFILES_ACTIVE=otel smoke_run_go_example 60
echo "== OK =="
