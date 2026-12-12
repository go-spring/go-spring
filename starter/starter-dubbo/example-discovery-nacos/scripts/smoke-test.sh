#!/usr/bin/env bash
#
# Smoke test for the nacos service registration & discovery example. Brings up a
# local nacos via docker compose, starts the provider (registers greet.GreetService
# into nacos), runs the consumer (discovers the provider through etcd, calls it and
# asserts the echoed value), then tears everything down. Skipped gracefully when
# docker is unavailable.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker

provider_pid=""
provider_bin=""
smoke_cleanup() {
    rm -f "${SMOKE_OUT:-}"
    [ -n "${provider_pid}" ] && kill "${provider_pid}" 2>/dev/null || true
    [ -n "${provider_bin}" ] && rm -rf "$(dirname "${provider_bin}")" 2>/dev/null || true
}

compose up -d

smoke_wait_tcp 127.0.0.1 8848

# Port 8848 opens several seconds before Nacos answers requests. Starting the
# provider earlier makes its interface->application mapping publish fail, and
# the consumer then cannot discover it. Poll the readiness endpoint instead.
for _ in $(seq 1 90); do
    if curl -sf http://127.0.0.1:8848/nacos/v1/console/health/readiness >/dev/null 2>&1; then
        break
    fi
    sleep 1
done

# Start the provider; it registers into the discovery center and serves Triple on :20000.
# Build to a temp binary and run it directly — "go run ./provider" would leave the
# compiled child orphaned when killed.
provider_bin="$(mktemp -d)/provider"
go build -o "${provider_bin}" ./provider
"${provider_bin}" &
provider_pid=$!

smoke_wait_tcp 127.0.0.1 20000

# Run the consumer and assert the RPC round-tripped.
consumer_out="$(mktemp)"
go run ./consumer 2>&1 | tee "${consumer_out}" || true

if ! grep -q "Response from discovered provider: Hello, Dubbo-Go!" "${consumer_out}"; then
    echo "FAIL: consumer did not get the expected greeting"
    rm -f "${consumer_out}"
    exit 1
fi
rm -f "${consumer_out}"
echo "OK: consumer discovered the provider through nacos and got the expected greeting"
echo "smoke test passed"
