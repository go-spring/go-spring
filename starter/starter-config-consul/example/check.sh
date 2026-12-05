#!/usr/bin/env bash
#
# Smoke test for starter-config-consul. Brings up a dev-mode Consul via docker
# compose, runs the example (which self-asserts and exits non-zero on failure),
# then tears the container down. Skipped gracefully when docker is unavailable.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d

# Wait for the Consul HTTP API via the leader status endpoint. A raw TCP probe
# (/dev/tcp) both fails in some shells and accepts before Consul finishes
# booting; the leader endpoint is the real readiness signal.
echo "== waiting for the service to be ready =="
for _ in $(seq 1 60); do
    if curl -fsS "http://127.0.0.1:8500/v1/status/leader" >/dev/null 2>&1; then
        break
    fi
    sleep 1
done

smoke_run_go_example 60
echo "== OK =="
exit 0
