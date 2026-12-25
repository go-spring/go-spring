#!/usr/bin/env bash
#
# Smoke test for the dubbo-go Triple (gRPC/HTTP2) example, extended to exercise
# the built-in observability stack. Brings up etcd plus the observability
# backends via docker compose, starts the provider (registers
# greet.GreetService into etcd, exposes Prometheus metrics on :9090, exports
# traces to :4317, writes JSON logs to logs/), runs the consumer (discovers the
# provider, calls it, and prints the echoed value), then tears everything down.
# Skipped gracefully when docker is unavailable.
#
# The app is the same for every backend "stack"; pick one by name:
#
#   scripts/smoke-test.sh               # 1-classic: Prometheus + Jaeger + Loki (direct, no collector)
#   scripts/smoke-test.sh 2-collector   # OTel Collector fan-out -> Jaeger/Prometheus/Loki
#   scripts/smoke-test.sh 3-lgtm        # OTel Collector -> Tempo/Prometheus/Loki (+correlation)
#   scripts/smoke-test.sh 5-elastic     # OTel Collector -> Elasticsearch/Kibana
#
# Only which container owns :4317 / scrapes :9090 / tails ./logs changes —
# that is the point of the example: instrumentation stays put, the backend is
# pluggable.
#
# Verification is "endpoint + liveness" (not "data landed"): we assert the
# provider's /metrics endpoint serves dubbo metrics, the RPC round-trips, the
# request counter climbs, and the stack's containers stay up. Confirming the
# data is actually queryable in each backend UI is the manual step documented
# in the README.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"

STACK="${1:-1-classic}"
if [ "${STACK}" = "1-classic" ]; then
    smoke_require_docker
else
    STACK_DIR="${PWD}/stacks/${STACK}"
    if [ ! -f "${STACK_DIR}/docker-compose.yml" ]; then
        echo "unknown stack '${STACK}'. available: 1-classic $(ls -1 stacks | tr '\n' ' ')"
        exit 2
    fi
    smoke_require_docker -f "${STACK_DIR}/docker-compose.yml" -p "starter-dubbo-observability-stack-${STACK}"
fi
echo "=== observability smoke test: stack '${STACK}' ==="

provider_pid=""
provider_bin=""
smoke_cleanup() {
    rm -f "${SMOKE_OUT:-}"
    [ -n "${provider_pid}" ] && kill "${provider_pid}" 2>/dev/null || true
    [ -n "${provider_bin}" ] && rm -rf "$(dirname "${provider_bin}")" 2>/dev/null || true
    rm -rf ./logs 2>/dev/null || true
    [ -z "${SMOKE_COMPOSE_DOWN:-}" ] || compose down -v >/dev/null 2>&1 || true
}

# Create the log dir up front so Promtail's / the collector's bind-mount
# attaches to a host-created directory (not one docker fabricates as root).
mkdir -p ./logs

compose up -d

# Wait for etcd (registry) and the OTLP ingress (Jaeger in 1-classic, the
# collector in the other stacks). Loki is best-effort: Promtail buffers, and
# log delivery is not asserted here. Elasticsearch is slow to warm up and the
# collector depends on it being healthy, so the elastic stack gets a longer
# runway before the OTLP ingress can accept.
otlp_tries=30
if [ "${STACK}" = "5-elastic" ]; then
    echo "waiting for Elasticsearch to warm up (this can take a minute)..."
    smoke_wait_tcp 127.0.0.1 9200 120
    otlp_tries=120
fi
smoke_wait_tcp 127.0.0.1 2379
smoke_wait_tcp 127.0.0.1 4317 "${otlp_tries}" || { echo "OTLP ingress (:4317) not ready"; exit 1; }

# Start the provider; it registers into etcd, serves Triple on :20000 and
# exposes Prometheus metrics on :9090. Build to a temp binary and run it
# directly — "go run ./provider" would leave the compiled child orphaned when
# killed.
provider_bin="$(mktemp -d)/provider"
go build -o "${provider_bin}" ./provider
"${provider_bin}" &
provider_pid=$!
smoke_wait_tcp 127.0.0.1 20000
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
# needs no env-var overrides. The consumer makes one canonical call plus a
# batch of further calls, so the observability backends receive real volume
# (many spans, climbing counters, several log lines) rather than a single
# sample. Capture stdout to assert on the echoed value — the consumer runs via
# gs.Run, which exits 0 even if wiring fails, so the exit code alone is not a
# reliable smoke signal.
consumer_out="$(mktemp)"
go run ./consumer 2>&1 | tee "${consumer_out}" || true

# Assertion 2: the RPC round-tripped.
if ! grep -q "Response from discovered provider: Hello, Dubbo-Go!" "${consumer_out}"; then
    echo "FAIL: consumer did not get the expected greeting"
    rm -f "${consumer_out}"
    exit 1
fi
rm -f "${consumer_out}"
echo "OK: consumer discovered the provider and got the expected greeting"

# Assertion 3: the batch actually produced metric volume. The provider's
# per-method request counter is served locally on /metrics and is cumulative,
# so after the consumer finishes it reflects every call (canonical + batch).
# We assert it climbed well past 1 — proof the enriched load reached the
# provider and is being counted (this is provider-local and deterministic;
# whether it then landed in the stack's backends is the README's manual step).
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

# Assertion 4: the stack's backends are still up (none crashed).
if compose ps --status exited -q 2>/dev/null | grep -q .; then
    echo "FAIL: an observability backend container exited"
    compose ps
    exit 1
fi
echo "OK: stack '${STACK}' backends are up"
echo "smoke test passed (stack: ${STACK})"
