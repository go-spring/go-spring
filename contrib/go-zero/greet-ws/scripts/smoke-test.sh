
#!/usr/bin/env bash
#
# Smoke test for the go-zero WebSocket example. Starts the provider (serves
# WS on :8890), runs the gorilla/websocket consumer (dials the provider,
# exchanges one JSON frame and self-asserts, exits non-zero on mismatch), then
# tears everything down. No backend is needed: WS rides on rest.Server, which
# has no service discovery and registers nowhere.
#
# Verification is the consumer self-assertion: its exit code is the result.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"

provider_pid=""
provider_bin=""
smoke_cleanup() {
    rm -f "${SMOKE_OUT:-}"
    [ -n "${provider_pid}" ] && kill "${provider_pid}" 2>/dev/null || true
    [ -n "${provider_bin}" ] && rm -rf "$(dirname "${provider_bin}")" 2>/dev/null || true
    rm -rf ./logs 2>/dev/null || true
}

# The provider's root FileLogger writes to ./logs and does not create it.
mkdir -p ./logs

# Start the provider; it chdirs into the module root, loads conf/app.properties,
# serves WS on :8890 (the HTTP upgrade handshake shares that port). Build to a temp
# binary and run it directly — "go run ./provider" would leave the compiled
# child orphaned when killed (the signal hits the go-run wrapper, not its
# child), so the provider would keep holding the port.
provider_bin="$(mktemp -d)/provider"
go build -o "${provider_bin}" ./provider
"${provider_bin}" &
provider_pid=$!

smoke_wait_tcp 127.0.0.1 8890

# Run the consumer. Its exit code IS the RPC result — the consumer
# os.Exit(1)s on any failure.
rc=0
go run ./consumer || rc=$?
if [ "${rc}" -ne 0 ]; then
    echo "FAIL: consumer exited with code ${rc}"
    exit 1
fi
echo "OK: consumer dialed the provider and got the expected greeting"

echo "smoke test passed"
