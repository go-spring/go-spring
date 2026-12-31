#!/usr/bin/env bash
#
# Smoke test for the etcd service registration & discovery example. Brings up a
# local etcd via docker compose, starts the provider (registers greet.GreetService
# into etcd), runs the consumer (discovers the provider through etcd, calls it and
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

smoke_wait_healthy starter-dubbo-discovery-etcd 60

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
echo "OK: consumer discovered the provider through etcd and got the expected greeting"
echo "smoke test passed"
