#!/usr/bin/env bash
#
# Smoke test for starter-go-zero/zrpc etcd naming. Starts etcd, then runs the
# example on the host: two zrpc instances register under one key and the client
# resolves both, asserting each instance answered through the x-instance
# header. The example exits non-zero on failure.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p starter-go-zero-naming -f docker-compose.yml

compose up -d etcd
smoke_wait_tcp 127.0.0.1 2379

smoke_run_go_example 60

# The app already exits non-zero if an instance is missed; this pins the
# success marker in its output as well.
grep -q "PASS: both instances reached via etcd key" "${SMOKE_OUT}"
echo "== OK =="
