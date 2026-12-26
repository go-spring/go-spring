#!/usr/bin/env bash
#
# Smoke test for starter-elasticsearch. Brings up Elasticsearch via docker
# compose and runs the basic example (HealthCheck + Index/Get/Search).
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d elasticsearch

# Wait for Elasticsearch to answer on its HTTP port (up to 120s; ES is slow to boot).
smoke_wait_http http://127.0.0.1:9200 120

smoke_run_go_example 60
echo "== OK =="
exit 0
