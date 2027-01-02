#!/usr/bin/env bash
#
# Smoke test for the dubbo-go REST (HTTP/1.1 + go-restful) example. Brings up
# etcd via docker compose, starts the provider (registers com.example.GreetService
# into etcd, serves REST on :20003, exposes Prometheus metrics on :9090, writes
# JSON logs to logs/ and stdout spans via the stdout OTel exporter), runs the
# consumer (discovers the provider through etcd, calls it, self-asserts, and
# exits non-zero on failure), then tears everything down. Skipped gracefully
# when docker is unavailable.
#
# Unlike the Triple/Dubbo/JSON-RPC sibling smoke tests, the consumer here makes
# only ONE call (no batch), so the request-volume assertion those siblings make
# is intentionally omitted; we assert the RPC round-tripped, the metrics
# endpoint served dubbo_* metrics, logs were written under logs/, and after
# `sleep 6` (batch span flush) the provider's stdout holds a Greet span.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker

provider_pid=""
provider_bin=""
consumer_bin=""
smoke_cleanup() {
    rm -f "${SMOKE_OUT:-}"
    [ -n "${provider_pid}" ] && kill "${provider_pid}" 2>/dev/null || true
    [ -n "${provider_bin}" ] && rm -rf "$(dirname "${provider_bin}")" 2>/dev/null || true
    [ -n "${consumer_bin}" ] && rm -rf "$(dirname "${consumer_bin}")" 2>/dev/null || true
    rm -rf ./logs 2>/dev/null || true
    [ -z "${SMOKE_COMPOSE_DOWN:-}" ] || compose down -v >/dev/null 2>&1 || true
}

# Create the log dir up front so the file logger can write into it.
mkdir -p ./logs

compose up -d

# Wait for etcd (registry).
smoke_wait_healthy starter-dubbo-rest-etcd 60

# Start the provider; smoke.Run chdirs into provider/, loads conf/app.properties,
# registers into etcd, serves REST on :20003 and exposes Prometheus metrics on
# :9090. Build to a temp binary and run it directly — "go run ./provider" would
# leave the compiled child orphaned when killed (the signal hits the go-run
# wrapper, not its child), so the provider would keep holding the port.
provider_bin="$(mktemp -d)/provider"
go build -o "${provider_bin}" ./provider
"${provider_bin}" >./logs/provider.out 2>&1 &
provider_pid=$!

smoke_wait_tcp 127.0.0.1 20003
smoke_wait_tcp 127.0.0.1 9090  || { echo "provider metrics port not ready"; exit 1; }

# Assertion 1: the metrics endpoint serves dubbo metrics.
if command -v curl >/dev/null 2>&1; then
    if ! curl -fs http://127.0.0.1:9090/metrics | grep -q '^dubbo_'; then
        echo "FAIL: /metrics did not expose dubbo_* metrics"
        exit 1
    fi
    echo "OK: provider exposes dubbo_* metrics on :9090/metrics"
else
    echo "WARNING: curl not found — skipping /metrics assertion"
fi

# Run the consumer. Its exit code is the RPC result: smoke.Run ends the
# process with a non-zero status when the call or an assertion fails. Stdout is
# still captured to assert on the echoed line; the consumer makes a single call
# only (no batch), so there is no request-volume assertion.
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

# Assertion 2: the RPC round-tripped.
if ! grep -q "Response from discovered provider: Hello, Dubbo-Go!" "${consumer_out}"; then
    echo "FAIL: consumer did not get the expected greeting"
    rm -f "${consumer_out}"
    exit 1
fi
rm -f "${consumer_out}"
echo "OK: consumer discovered the provider and got the expected greeting"

# Assertion: logs are written and spans are exported to stdout. The batch span
# processor flushes periodically, so give it time before grepping stdout.
sleep 6
ls ./logs/*.log >/dev/null 2>&1 || { echo "FAIL: logs dir holds no log file"; exit 1; }
grep -q 'Greet' ./logs/provider.out || { echo "FAIL: provider stdout holds no trace span"; exit 1; }
echo "OK: logs written to ./logs and traces exported to stdout"

echo "smoke test passed"
