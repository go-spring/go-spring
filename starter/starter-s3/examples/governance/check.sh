#!/usr/bin/env bash
#
# Smoke test for starter-s3's governance example. Brings up MinIO via docker
# compose (unique container names), runs the example and verifies
# timeout/retry, breaker and rate-limit rules take effect and follow live edits
# of their rule files.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p gs-s3-governance
compose up -d

# Wait for the MinIO health endpoint (up to 60s).
smoke_wait_http http://127.0.0.1:19000/minio/health/live 60

smoke_run_go_example 60
echo "== OK =="
exit 0
