#!/usr/bin/env bash
#
# Smoke test for starter-milvus's governance example. Brings up a Milvus
# standalone (etcd + minio + milvus) via docker compose, runs the example and
# verifies timeout/retry, breaker and rate-limit rules take effect and follow
# live edits of their rule files.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p gs-milvus-governance
compose up -d

# Wait for the gRPC port (up to 120s; milvus boot is slow).
smoke_wait_tcp 127.0.0.1 19530 120

smoke_run_go_example 90
grep -q "milvus governance OK" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
echo "== OK =="
exit 0
