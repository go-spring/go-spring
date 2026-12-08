#!/usr/bin/env bash
#
# Smoke test for the goframe HTTP example, extended to exercise the observability
# stack. Brings up etcd plus the observability backends (Jaeger, Loki,
# Promtail) via docker compose, starts the provider (registers goframe.hello
# into etcd, exports traces to Jaeger over OTLP/HTTP, writes JSON app logs to
# logs/),
# runs the consumer (discovers the provider through etcd, calls it and
# self-asserts), then tears everything down. Skipped gracefully when docker is
# unavailable.
#
# Verification is "endpoint + liveness" (not "data landed"): we assert the HTTP
# call round-trips, the JSON log pipeline wrote provider.log, and the backend
# containers stay up.
# Confirming the data is actually queryable in Prometheus/Jaeger/Loki is a
# manual step (see README).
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

# Create the log dir up front so Promtail's bind-mount attaches to a
# host-created directory (not one docker fabricates as root).
mkdir -p ./logs

compose up -d

# Wait for etcd (registry) and Jaeger's OTLP/HTTP endpoint (trace export target).
# Loki is best-effort: Promtail buffers, and log delivery is not asserted here.
smoke_wait_tcp 127.0.0.1 2379
smoke_wait_tcp 127.0.0.1 4318

# Start the provider; it registers into etcd and serves HTTP on :8000.
# Build to a temp binary and run it directly — "go run" would leave the compiled
# child orphaned when killed (the signal hits the go-run wrapper, not its child).
provider_bin="$(mktemp -d)/provider"
go build -o "${provider_bin}" ./provider
"${provider_bin}" &
provider_pid=$!

smoke_wait_tcp 127.0.0.1 8000

# Run the consumer; its exit code is the smoke-test result. Capture stdout to
# also assert on the echoed body for robustness.
consumer_out="$(mktemp)"
rc=0
go run ./consumer 2>&1 | tee "${consumer_out}" || rc=$?

# Assertion 1: the HTTP call round-tripped.
if ! grep -q "Hello World!" "${consumer_out}"; then
    echo "FAIL: consumer did not get the expected body"
    rm -f "${consumer_out}"
    exit 1
fi
rm -f "${consumer_out}"
echo "OK: consumer discovered the provider and got the expected body"

# Assertion 2: the log pillar produced output. The root FileLogger writes the
# application's JSON log lines (go-spring lifecycle) to provider.log. We assert
# the file exists and is non-empty, proving the FileLogger sink is wired. Note
# goframe's glog (e.g. the business "handling hello request" line) is no longer
# bridged into go-spring and writes its own log. Whether the lines then reached
# Loki is the README's manual step.
if [ -f ./logs/provider.log ] && [ -s ./logs/provider.log ]; then
    echo "OK: provider.log carries JSON log lines"
else
    echo "FAIL: provider.log was not written"
    exit 1
fi

# Assertion 3: the observability backends are still up (none crashed).
if compose ps --status exited -q 2>/dev/null | grep -q .; then
    echo "FAIL: an observability backend container exited"
    compose ps
    exit 1
fi
echo "OK: observability backends (jaeger/loki/promtail) are up"

echo "smoke test passed"
exit "${rc}"
