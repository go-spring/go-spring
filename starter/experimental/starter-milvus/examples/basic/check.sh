#!/usr/bin/env bash
#
# Smoke test for starter-milvus. Brings up a Milvus standalone (etcd + minio +
# milvus) via docker compose, runs the example (create/insert/load/search
# round trip), then tears it down. Skipped gracefully when docker is
# unavailable.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p gs-milvus-example
compose up -d

# Wait for Milvus to pass its health check (up to 240s; milvus boot is slow).
smoke_wait_healthy milvus-standalone 240
smoke_run_go_example 90
grep -q "Milvus round trip OK:" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
echo "== OK =="
exit 0
