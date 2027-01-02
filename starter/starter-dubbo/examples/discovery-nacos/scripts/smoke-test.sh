#!/usr/bin/env bash
#
# Smoke test for the nacos service registration & discovery example. Brings up a
# local nacos via docker compose, starts the provider (registers greet.GreetService
# into nacos), runs the consumer (discovers the provider through nacos, calls it and
# asserts the echoed value), then tears everything down. Skipped gracefully when
# docker is unavailable.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker

provider_pid=""
provider_bin=""
consumer_bin=""
smoke_cleanup() {
    rm -f "${SMOKE_OUT:-}" "${SMOKE_BIN:-}"
    [ -z "${SMOKE_COMPOSE_DOWN:-}" ] || compose down -v >/dev/null 2>&1 || true
    [ -n "${provider_pid}" ] && kill "${provider_pid}" 2>/dev/null || true
    [ -n "${provider_bin}" ] && rm -rf "$(dirname "${provider_bin}")" 2>/dev/null || true
    [ -n "${consumer_bin}" ] && rm -rf "$(dirname "${consumer_bin}")" 2>/dev/null || true
}

compose up -d

# Nacos can take minutes to come up on a cold start (notably under amd64
# emulation), so give its readiness endpoint a longer budget than the default 30s.
smoke_wait_http http://127.0.0.1:8848/nacos/v1/console/health/readiness 180

# HTTP readiness is not enough: Nacos answers it before its gRPC channel (9848)
# can serve, and both the provider's interface->application mapping publish and
# the consumer's discovery read go through that channel. The SDK gives up after
# a few start-up attempts and dubbo-go does not retry, so probe the channel
# itself before starting either process.
go run ./scripts/wait-nacos 127.0.0.1:8848

# Start the provider; it registers into the discovery center and serves Triple on :20000.
# Build to a temp binary and run it directly — "go run ./provider" would leave the
# compiled child orphaned when killed.
provider_bin="$(mktemp -d)/provider"
go build -o "${provider_bin}" ./provider
"${provider_bin}" &
provider_pid=$!

smoke_wait_tcp 127.0.0.1 20000

# Run the consumer and assert the RPC round-tripped. Built to a temp
# binary like the provider — "go run" now and then reports the SIGTERM the
# consumer sends itself as a failure. Its exit code is checked too.
consumer_out="$(mktemp)"
consumer_bin="$(mktemp -d)/consumer"
go build -o "${consumer_bin}" ./consumer
rc=0
"${consumer_bin}" 2>&1 | tee "${consumer_out}" || rc=$?
if [ "${rc}" -ne 0 ]; then
    echo "FAIL: consumer exited with code ${rc}"
    rm -f "${consumer_out}"
    exit 1
fi

if ! grep -q "Response from discovered provider: Hello, Dubbo-Go!" "${consumer_out}"; then
    echo "FAIL: consumer did not get the expected greeting"
    rm -f "${consumer_out}"
    exit 1
fi
rm -f "${consumer_out}"
echo "OK: consumer discovered the provider through nacos and got the expected greeting"
echo "smoke test passed"
