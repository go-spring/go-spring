#!/usr/bin/env bash
#
# Smoke test for the Consul service registration & discovery example. Brings up a
# local Consul agent via docker compose, starts the provider (which registers the
# echo service into Consul), runs the consumer (which discovers the provider
# through Consul over both KitexProtobuf and gRPC, calls it and self-asserts,
# exiting non-zero on failure), then tears everything down. Skipped gracefully
# when docker is unavailable.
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

smoke_wait_tcp 127.0.0.1 8500

# Start the provider; it registers into Consul and serves on :8888. Build to a
# temp binary and run it directly — "go run" would leave the compiled child
# orphaned when killed.
provider_bin="$(mktemp -d)/provider"
go build -o "${provider_bin}" ./provider
"${provider_bin}" &
provider_pid=$!

smoke_wait_tcp 127.0.0.1 8888

# Consul marks a freshly registered service healthy only after its first check
# interval; give the TCP health check a moment before the consumer resolves.
sleep 3

# Run the consumer; its exit code is the smoke-test result.
rc=0
go run ./consumer || rc=$?
exit "${rc}"
