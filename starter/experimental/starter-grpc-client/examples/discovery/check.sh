#!/usr/bin/env bash
#
# Smoke test for the gRPC client-side discovery + load-balancing example. The
# example starts three in-process Echo backends and drives one balanced gRPC
# client, asserting even distribution, breaker eviction + recovery, and
# instance-kill drop. It self-asserts and exits non-zero on failure, so no
# external services (or docker) are required.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 60
grep -q "all load-balancing smoke assertions passed" "${SMOKE_OUT}" || { echo "ERROR: expected load-balancing marker not found in output" >&2; exit 1; }
echo "== OK =="
exit 0
