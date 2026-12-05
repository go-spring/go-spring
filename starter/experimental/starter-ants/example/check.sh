#!/usr/bin/env bash
#
# Smoke test for starter-ants. ants is a purely in-process goroutine pool with
# no external service, so this just runs the example, which self-asserts and
# exits non-zero on failure.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 30
echo "== OK =="
exit 0
