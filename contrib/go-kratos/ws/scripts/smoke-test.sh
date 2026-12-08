#!/usr/bin/env bash
#
# Smoke test for the go-kratos WebSocket registry example. Brings up etcd via
# docker compose, starts the provider (registers the kratos-ws server
# "kratos-ws" into etcd, serves WebSocket on :9002, writes JSON business logs to
# logs/), runs the consumer (dials the WS provider directly, sends a framed
# request, asserts the echo, exits non-zero on failure), then tears everything
# down. Skipped gracefully when docker is unavailable.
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
    compose down -v >/dev/null 2>&1 || true
    rm -rf ./logs 2>/dev/null || true
}

# The provider's root FileLogger writes to ./logs and does not create it.
mkdir -p ./logs

compose up -d

# etcd (the registry) must be up before the provider tries to register.
smoke_wait_tcp 127.0.0.1 2379

# Start the provider; it registers into etcd and serves WebSocket on :9002.
# Build to a temp binary and run it directly — "go run" would leave the compiled
# child orphaned when killed (the signal hits the go-run wrapper, not its
# child), so the provider would keep holding the port.
provider_bin="$(mktemp -d)/provider"
go build -o "${provider_bin}" ./provider
"${provider_bin}" &
provider_pid=$!

smoke_wait_tcp 127.0.0.1 9002

# Run the consumer; it dials the provider's WebSocket endpoint directly and
# performs a framed round trip. Capture stdout to assert on the echoed value.
consumer_out="$(mktemp)"
go run ./consumer 2>&1 | tee "${consumer_out}" || true

if ! grep -q "Response from discovered provider (WebSocket): Hello Kratos-WS" "${consumer_out}"; then
    echo "FAIL: consumer did not get the expected WebSocket greeting"
    rm -f "${consumer_out}"
    exit 1
fi
rm -f "${consumer_out}"
echo "OK: consumer discovered the provider and got the expected WebSocket greeting"

echo "smoke test passed"
