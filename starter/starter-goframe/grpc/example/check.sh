#!/usr/bin/env bash
#
# Smoke test for starter-goframe/grpc. Runs the example, which self-asserts its
# routes and exits non-zero on failure. No external service is needed.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 30
echo "== OK =="
