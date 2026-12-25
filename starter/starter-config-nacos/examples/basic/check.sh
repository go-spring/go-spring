#!/usr/bin/env bash
#
# Smoke test for starter-config-nacos. Brings up a standalone Nacos via docker
# compose, runs the example (which self-asserts and exits non-zero on failure),
# then tears the container down. Skipped gracefully when docker is unavailable.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d

# Wait for the Nacos readiness endpoint (and thus the HTTP port the example
# uses). A raw TCP probe (/dev/tcp) both fails in some shells and accepts
# before Nacos finishes booting, racing the example's first publish; the
# readiness endpoint is the real signal. Nacos 3.2+ removed the v1 endpoint,
# so fall back to the v3 admin state API. Nacos boot is slow, allow up to 3min.
echo "== waiting for the service to be ready =="
for _ in $(seq 1 90); do
    if curl -fsS "http://127.0.0.1:8848/nacos/v1/console/health/readiness" >/dev/null 2>&1; then
        break
    fi
    if curl -fsS "http://127.0.0.1:8848/nacos/v3/admin/core/state" >/dev/null 2>&1; then
        break
    fi
    # Polaris (Nacos protocol compatible) exposes its OpenAPI on 8090.
    if curl -fsS "http://127.0.0.1:8090/" >/dev/null 2>&1; then
        break
    fi
    sleep 2
done

smoke_run_go_example 60

echo "== config conformance =="
bash ../../conformance/check.sh

echo "== OK =="
exit 0
