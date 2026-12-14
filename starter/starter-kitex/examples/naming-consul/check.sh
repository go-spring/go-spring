#!/usr/bin/env bash
#
# Smoke test for starter-kitex examples/naming-consul. Starts Consul, then runs
# the example, which registers one instance, calls the service by name, and
# then stops the native server and asserts it is deregistered and calls no
# longer succeed. Needs docker; skipped gracefully without it.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p starter-kitex-naming -f docker-compose.yml

compose up -d consul
smoke_wait_tcp 127.0.0.1 8500

# The HTTP port opens before the dev agent elects itself leader.
echo "== waiting for consul leader =="
for _ in $(seq 1 30); do
    if curl -fsS http://127.0.0.1:8500/v1/status/leader 2>/dev/null | grep -q ':8300'; then
        break
    fi
    sleep 1
done

export CONSUL_ADDR=127.0.0.1:8500
smoke_run_go_example 90

if ! grep -q "SMOKE OK" "${SMOKE_OUT}"; then
    echo "ERROR: the example exited before reaching its final assertion" >&2
    exit 1
fi
echo "== OK =="
