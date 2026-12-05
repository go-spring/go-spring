#!/usr/bin/env bash
#
# Smoke test for starter-goframe/tcp. Runs the example, which self-asserts the
# TCP line-echo round-trip and exits non-zero on failure. No external services are required.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 30
echo "== OK =="
exit 0
