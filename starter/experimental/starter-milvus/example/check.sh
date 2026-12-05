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

# Wait for the gRPC port (up to 120s; milvus boot is slow).
smoke_wait_tcp 127.0.0.1 19530 120
smoke_run_go_example 90
grep -q "Milvus round trip OK:" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
echo "== OK =="
exit 0
