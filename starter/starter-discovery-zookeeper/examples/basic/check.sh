#!/usr/bin/env bash
#
# Smoke test for starter-discovery-zookeeper. Two parts:
#
#   1. Unit tests — the offline verification (id/path derivation). The
#      stdlib/discovery Registry seam itself is covered in that package.
#   2. End-to-end boot — starts a ZooKeeper node via docker compose, boots the
#      example (which registers, lists the znodes back, prints the instance, then
#      SIGTERMs itself so the deregister-on-shutdown path runs), and checks the
#      example saw its own registration. Skipped gracefully without docker.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"

# 1. Unit tests at the module root. -gcflags is required by the assert package's
#    mockey dependency.
echo "== unit tests =="
go test -gcflags="all=-N -l" ./...

# 2. End-to-end boot against a real ZooKeeper node.
smoke_require_docker
compose up -d

# Wait for ZooKeeper to answer the "ruok" four-letter command with "imok" (up to 60s).
echo "== waiting for the service to be ready =="
for _ in $(seq 1 60); do
    if [ "$( (echo ruok; sleep 1) | nc 127.0.0.1 2181 2>/dev/null)" = "imok" ]; then
        break
    fi
    sleep 1
done

rc=0
MOCKEY_CHECK_GCFLAGS=false smoke_run_go_example 40 || rc=$?
if ! grep -q "discovered endpoint=" "${SMOKE_OUT}"; then
    echo "FAIL: example did not observe its own registration in ZooKeeper"
    exit 1
fi
if [ "${rc}" -ne 0 ]; then
    echo "== FAILED ==" >&2
    exit "${rc}"
fi
echo "== OK =="
exit 0
