#!/usr/bin/env bash
# Load test for starter-elasticsearch. Spins up Elasticsearch via docker-compose,
# runs the example-load binary against it, and lets it self-exit after the load
# window.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d
# Wait for Elasticsearch to answer on its HTTP port (up to 120s; ES is slow to boot).
smoke_wait_http http://127.0.0.1:9200 120
smoke_run_go_example 90
echo "== OK =="
exit 0
