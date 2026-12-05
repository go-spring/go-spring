#!/usr/bin/env bash
#
# Smoke test for starter-websocket-coder. Runs the example, which self-asserts
# WebSocket text/JSON echo and middleware gating (coder/websocket library).
# No external services are required.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 30
echo "== OK =="
exit 0
