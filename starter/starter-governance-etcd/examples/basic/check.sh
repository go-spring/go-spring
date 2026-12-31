#!/usr/bin/env bash
#
# Smoke test for starter-governance-etcd. Brings up a standalone etcd via docker
# compose, runs the example (which self-asserts and exits non-zero on failure),
# then tears the container down. Skipped gracefully when docker is unavailable.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d

# Wait for etcd to pass its health check. etcd boots fast, but allow up to 60s.
smoke_wait_healthy starter-governance-etcd 60
sleep 2

smoke_run_go_example 60
echo "== OK =="
exit 0
