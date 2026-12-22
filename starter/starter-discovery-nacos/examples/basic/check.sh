#!/usr/bin/env bash
#
# Smoke test for starter-discovery-nacos. Two parts:
#
#   1. Unit tests — the offline verification (addr fail-fast). The
#      stdlib/discovery Registry seam itself is covered in that package.
#   2. End-to-end boot — starts a Nacos standalone server via docker compose,
#      boots the example (which registers, reads the naming service back, prints
#      the instance, then SIGTERMs itself so the deregister-on-shutdown path
#      runs), and checks the example saw its own registration. Skipped gracefully
#      without docker.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"

# 1. Unit tests at the module root. -gcflags is required by the assert package's
#    mockey dependency.
echo "== unit tests =="
go test -gcflags="all=-N -l" ./...

# 2. End-to-end boot against a real Nacos server.
smoke_require_docker
compose up -d

# Wait for Nacos to report readiness (up to 120s; first boot is slow). Nacos
# 3.2+ removed the v1 endpoint, so fall back to the v3 admin state API.
smoke_wait_http "http://127.0.0.1:8848/nacos/v1/console/health/readiness http://127.0.0.1:8848/nacos/v3/admin/core/state http://127.0.0.1:8090/" 120

rc=0
MOCKEY_CHECK_GCFLAGS=false smoke_run_go_example 60 || rc=$?
if ! grep -q "registered addr=" "${SMOKE_OUT}"; then
    echo "FAIL: example did not observe its own registration in Nacos"
    exit 1
fi
ready_line="$(grep -n -m1 "ready to serve requests" "${SMOKE_OUT}" | cut -d: -f1)"
reg_line="$(grep -n -m1 "register instance success" "${SMOKE_OUT}" | cut -d: -f1)"
if [ -z "${ready_line}" ] || [ -z "${reg_line}" ] || [ "${ready_line}" -ge "${reg_line}" ]; then
    echo "FAIL: instance registered before the app was ready (ready=${ready_line}, register=${reg_line})"
    exit 1
fi
if [ "${rc}" -ne 0 ]; then
    echo "== FAILED ==" >&2
    exit "${rc}"
fi
echo "== OK =="
exit 0
