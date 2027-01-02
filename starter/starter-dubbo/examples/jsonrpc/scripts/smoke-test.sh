#!/usr/bin/env bash
#
# Smoke test for the dubbo-go JSON-RPC example. Brings up etcd via docker
# compose, starts the provider (registers com.example.GreetService into etcd,
# serves JSON-RPC on :20002, exposes Prometheus metrics on :9090, writes JSON
# logs to logs/ and stdout spans via the stdout OTel exporter), runs the consumer
# (discovers the provider, calls it, and prints the echoed value), then tears
# everything down. Skipped gracefully when docker is unavailable.
#
# Assertions: the provider's /metrics endpoint serves dubbo_* metrics and the
# Greet counter climbs with the batch calls, the RPC round-trips, log files are
# written under logs/, and after `sleep 6` (batch span flush) the provider's
# stdout holds a Greet span.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"

# Disable the json/v2 experiment for the provider build/run below. On a go1.26
# toolchain with jsonv2 on (the default here), dubbo-go's JSON-RPC codec hits an
# upstream bug: protocol/jsonrpc/json.go's serverRequest.UnmarshalJSON recurses
# infinitely and the provider crashes on the first request, so the consumer sees
# "connection refused". nojsonv2 reverts to encoding/json v1 and the round-trip
# works. Scoped to this script; it does not touch the global go env.
export GOEXPERIMENT=nojsonv2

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
smoke_wait_healthy starter-dubbo-jsonrpc-etcd 60

# Start the provider; it registers into etcd, serves JSON-RPC on :20002 and
# exposes Prometheus metrics on :9090. Build to a temp binary and run it
# directly — "go run ./provider" would leave the compiled child orphaned when
# killed.
provider_bin="$(mktemp -d)/provider"
go build -o "${provider_bin}" ./provider
"${provider_bin}" >./logs/provider.out 2>&1 &
provider_pid=$!

smoke_wait_tcp 127.0.0.1 20002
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

# Run the consumer. It loads its own consumer/conf/app.properties (metrics on
# :9091, logs to consumer.log), so it no longer collides with the provider and
# needs no env-var overrides. The consumer makes one canonical call plus a batch
# of further calls, so the observability output gets real volume (many spans,
# climbing counters, several log lines) rather than a single sample.
# Capture stdout to assert on the echoed value. Built to a temp binary like the provider —
# "go run" now and then reports the SIGTERM the consumer sends itself as a
# failure. Its exit code is checked too.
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

# Assertion 3: the batch actually produced metric volume. The provider's
# per-method request counter is served locally on /metrics and is cumulative, so
# after the consumer finishes it reflects every call (canonical + batch). We
# assert it climbed well past 1 — proof the enriched load reached the provider
# and is being counted.
if command -v curl >/dev/null 2>&1; then
    served="$(curl -fs http://127.0.0.1:9090/metrics \
        | awk '/^dubbo_provider_requests_total\{.*method="Greet".*\}/ {v=$NF} END {print v+0}')"
    if [ "${served:-0}" -lt 10 ]; then
        echo "FAIL: provider counted only ${served:-0} Greet requests, expected >= 10"
        exit 1
    fi
    echo "OK: provider counted ${served} Greet requests (enriched batch landed as metrics)"
else
    echo "WARNING: curl not found — skipping request-volume assertion"
fi

# Assertion: logs are written and spans are exported to stdout. The batch span
# processor flushes periodically, so give it time before grepping stdout.
sleep 6
ls ./logs/*.log >/dev/null 2>&1 || { echo "FAIL: logs dir holds no log file"; exit 1; }
grep -q 'Greet' ./logs/provider.out || { echo "FAIL: provider stdout holds no trace span"; exit 1; }
echo "OK: logs written to ./logs and traces exported to stdout"

echo "smoke test passed"
