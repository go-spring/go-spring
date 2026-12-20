#!/usr/bin/env bash
#
# Smoke test for the gRPC client-side load-balancing adapter built on
# go-spring.org/spring/loadbalance. The example starts three in-process Echo
# backends and drives one balanced gRPC client, asserting even distribution,
# breaker eviction + recovery, and instance-kill drop. It self-asserts and exits
# non-zero on failure, so no external services (or docker) are required.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 60
echo "== OK =="
exit 0
