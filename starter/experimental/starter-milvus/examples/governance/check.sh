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

# Wait for Milvus to pass its health check (up to 240s; milvus boot is slow).
smoke_wait_healthy milvus-governance-standalone 240

smoke_run_go_example 90
grep -q "milvus governance OK" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
echo "== OK =="
exit 0
