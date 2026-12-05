#!/usr/bin/env bash
#
# Smoke test for starter-dubbo. The example is a purely in-process Dubbo RPC
# server with no external service — it self-asserts and exits non-zero on failure.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 40
echo "== OK =="
exit 0
