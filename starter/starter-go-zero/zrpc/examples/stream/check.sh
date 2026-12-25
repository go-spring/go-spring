#!/usr/bin/env bash
#
# Smoke test for starter-go-zero/zrpc streaming. The example registers a
# hand-written grpc.ServiceDesc through a ServiceRegistrar, then drives a
# server-streaming and a client-streaming method with raw grpc.ClientConn
# streams, asserting the ordered replies and the clean end of each. It exits
# non-zero on failure. No external service is needed.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 40

# The app already exits non-zero on failure; this pins its success markers too.
grep -q "PASS: server streaming delivered 1..5 in order and closed cleanly" "${SMOKE_OUT}"
grep -q "PASS: client streaming summed 1..10 and closed cleanly" "${SMOKE_OUT}"
echo "== OK =="
