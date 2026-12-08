#!/usr/bin/env bash
#
# Smoke test for the goframe raw-TCP registry example. Brings up a local
# etcd via docker compose, starts the provider (which registers
# goframe.tcp.echo into etcd on port 8003), runs the consumer (which
# discovers the provider through etcd, dials tcp://<host>:<port>, sends a
# line-delimited frame and self-asserts on the echo, exiting non-zero on
# failure), then tears everything down. Skipped gracefully when docker is
# unavailable.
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
}

# The provider's root FileLogger writes to ./logs and does not create it.
mkdir -p ./logs

compose up -d

# Wait for etcd to accept TCP connections (up to 30s).
smoke_wait_tcp 127.0.0.1 2379

# Start the provider; it registers into etcd and serves on :8003. Build to a
# temp binary and run it directly — "go run" would leave the compiled child
# orphaned when killed (the signal hits the go-run wrapper, not its child),
# so the provider would keep holding the port.
provider_bin="$(mktemp -d)/provider"
go build -o "${provider_bin}" ./provider
"${provider_bin}" &
provider_pid=$!

# Wait for the provider's TCP port to accept connections (up to 30s).
smoke_wait_tcp 127.0.0.1 8003

# Run the consumer; its exit code is the smoke-test result.
rc=0
go run ./consumer || rc=$?
exit "${rc}"
