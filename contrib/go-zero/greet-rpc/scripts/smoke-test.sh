#!/usr/bin/env bash
#
# Smoke test for the go-zero zRPC example. Brings up etcd via docker compose,
# starts the provider (registers greet.rpc into etcd, serves zRPC on :8081),
# runs the raw zrpc consumer (discovers the provider through etcd, calls it,
# self-asserts, exits non-zero on failure), then tears everything down.
# Skipped gracefully when docker is unavailable.
#
# Verification is the consumer self-assertion: its exit code is the result.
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

# Start the provider; it chdirs into the module root, loads conf/app.properties,
# registers greet.rpc into etcd and serves zRPC on :8081. Build to a temp
# binary and run it directly — "go run ./provider" would leave the compiled
# child orphaned when killed (the signal hits the go-run wrapper, not its
# child), so the provider would keep holding the port.
provider_bin="$(mktemp -d)/provider"
go build -o "${provider_bin}" ./provider
"${provider_bin}" &
provider_pid=$!

smoke_wait_tcp 127.0.0.1 8081

# Run the consumer. Its exit code IS the RPC result — the zrpc consumer
# os.Exit(1)s on any failure.
rc=0
go run ./consumer || rc=$?
if [ "${rc}" -ne 0 ]; then
    echo "FAIL: consumer exited with code ${rc}"
    exit 1
fi
echo "OK: consumer discovered and called the provider through etcd"

echo "smoke test passed"
