#!/usr/bin/env bash
#
# Smoke test for the etcd naming example: starts etcd, runs the example, which
# registers two gRPC instances under one service name, resolves that name, and
# asserts both instances answer and that shutdown deregisters them. The example
# self-asserts and exits non-zero on failure.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p starter-goframe-grpc-naming -f docker-compose.yml

compose up -d etcd
smoke_wait_tcp 127.0.0.1 2379
smoke_wait_healthy starter-goframe-grpc-naming-etcd 60

export ETCD_ADDR=127.0.0.1:2379
smoke_run_go_example 60
echo "== OK =="
