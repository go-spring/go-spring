#!/usr/bin/env bash
#
# Smoke test for the observability backend stacks. Runs the same starter-otel
# emitter app against each backend stack and asserts M/T/L actually land in the
# backends:
#
#   scripts/smoke-test.sh                 # classic: Jaeger + Prometheus + Loki
#   scripts/smoke-test.sh 2-collector     # OTel Collector fan-out -> Jaeger/Prometheus/Loki
#   scripts/smoke-test.sh 3-lgtm          # OTel Collector -> Tempo/Prometheus/Loki
#   scripts/smoke-test.sh 5-elastic       # OTel Collector -> Elasticsearch/Kibana
#
# Skipped gracefully when docker is unavailable.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"

STACK="${1:-classic}"
if [ "${STACK}" = "classic" ]; then
    smoke_require_docker
else
    STACK_DIR="${PWD}/stacks/${STACK}"
    if [ ! -f "${STACK_DIR}/docker-compose.yml" ]; then
        echo "unknown stack '${STACK}'. available: classic $(ls -1 stacks | tr '\n' ' ')"
        exit 2
    fi
    smoke_require_docker -f "${STACK_DIR}/docker-compose.yml" -p "starter-otel-observability-stack-${STACK}"
fi

app_pid=""
app_bin=""
smoke_cleanup() {
    rm -f "${SMOKE_OUT:-}" "${SMOKE_BIN:-}"
    [ -n "${app_pid}" ] && kill "${app_pid}" 2>/dev/null || true
    [ -n "${app_bin}" ] && rm -f "${app_bin}" 2>/dev/null || true
    rm -rf ./logs ./app.out 2>/dev/null || true
    [ -z "${SMOKE_COMPOSE_DOWN:-}" ] || compose down -v >/dev/null 2>&1 || true
}

mkdir -p ./logs
compose up -d

# Wait for every backend the stack needs before starting the app. The collector
# has no readiness endpoint of its own, so 4317 is the one port still waited on.
case "${STACK}" in
classic | 2-collector)
    smoke_wait_tcp 127.0.0.1 4317 60
    smoke_wait_http http://127.0.0.1:16686/ 60
    smoke_wait_http http://127.0.0.1:9099/-/ready 60
    smoke_wait_http http://127.0.0.1:3100/ready 60
    ;;
3-lgtm)
    smoke_wait_tcp 127.0.0.1 4317 60
    smoke_wait_http http://127.0.0.1:3200/ready 60
    smoke_wait_http http://127.0.0.1:9099/-/ready 60
    smoke_wait_http http://127.0.0.1:3100/ready 60
    ;;
5-elastic)
    echo "== waiting for Elasticsearch to warm up (this can take a minute) =="
    smoke_wait_tcp 127.0.0.1 4317 120
    # Elasticsearch opens 9200 before its cluster state is green or yellow.
    smoke_wait_healthy starter-otel-observability-stack-elastic-es 240
    ;;
esac

app_bin="$(mktemp)"
go build -o "${app_bin}" .
"${app_bin}" >./app.out 2>&1 &
app_pid=$!

smoke_wait_tcp 127.0.0.1 9090 30
if ! curl -fsS http://127.0.0.1:9090/metrics | grep -q 'otel_stack_demo_operations'; then
    echo "ERROR: app /metrics has no otel_stack_demo_operations series" >&2
    exit 1
fi
echo "== app emits metrics on :9090 =="

# The app writes one JSON business log line with trace_id/span_id; wait for it
# (it is the source every log pipeline ships from).
for _ in $(seq 1 30); do
    if [ -f ./logs/app.log ] && grep -q 'observability stack demo request' ./logs/app.log; then
        break
    fi
    sleep 1
done
if ! grep -q 'trace_id' ./logs/app.log; then
    echo "ERROR: app log line has no trace_id" >&2
    exit 1
fi
echo "== app emits correlated log line =="

wait_until() {
    local secs=$1
    shift
    local deadline=$((SECONDS + secs))
    while [ $((SECONDS)) -lt "${deadline}" ]; do
        if "$@" >/dev/null 2>&1; then
            return 0
        fi
        sleep 1
    done
    return 1
}

jaeger_has_trace() {
    curl -fsS 'http://127.0.0.1:16686/api/traces?service=otel-stack-demo&limit=20' | grep -q 'otel-stack-demo-request'
}
prom_has_metric() {
    curl -fsS -G --data-urlencode 'query=otel_stack_demo_operations_total' 'http://127.0.0.1:9099/api/v1/query' | grep -q '"status":"success".*"result":\[{'
}
loki_has_log() {
    local q
    for q in '{job="otel-stack-demo"}' '{service_name="otel-stack-demo"}' '{service.name="otel-stack-demo"}'; do
        if curl -fsS -G --data-urlencode "query=${q}" 'http://127.0.0.1:3100/loki/api/v1/query' | grep -q 'observability stack demo request'; then
            return 0
        fi
    done
    return 1
}
tempo_has_trace() {
    local now start
    now=$(date +%s)
    start=$((now - 3600))
    curl -fsS "http://127.0.0.1:3200/api/search?tags=service.name%3Dotel-stack-demo&start=${start}&end=${now}&limit=20" | grep -q 'traceID'
}
es_has_signals() {
    local body
    body="$(curl -fsS 'http://127.0.0.1:9200/_cat/indices/*otel-stack-demo*?h=index,docs.count')" || return 1
    grep -q 'traces-otel-stack-demo' <<<"${body}" && grep -q 'logs-otel-stack-demo' <<<"${body}" && grep -q 'metrics-otel-stack-demo' <<<"${body}" || return 1
    # every matched index must hold at least one document
    ! grep -qE ' [0]{1,}$' <<<"${body}"
}

case "${STACK}" in
classic | 2-collector)
    wait_until 60 jaeger_has_trace || { echo "ERROR: Jaeger holds no otel-stack-demo trace" >&2; exit 1; }
    echo "== Jaeger holds otel-stack-demo trace =="
    wait_until 30 prom_has_metric || { echo "ERROR: Prometheus holds no otel_stack_demo_operations metric" >&2; exit 1; }
    echo "== Prometheus holds otel_stack_demo_operations metric =="
    wait_until 30 loki_has_log || { echo "ERROR: Loki holds no otel-stack-demo log line" >&2; exit 1; }
    echo "== Loki holds otel-stack-demo log line =="
    ;;
3-lgtm)
    wait_until 60 tempo_has_trace || { echo "ERROR: Tempo holds no otel-stack-demo trace" >&2; exit 1; }
    echo "== Tempo holds otel-stack-demo trace =="
    wait_until 30 prom_has_metric || { echo "ERROR: Prometheus holds no otel_stack_demo_operations metric" >&2; exit 1; }
    echo "== Prometheus holds otel_stack_demo_operations metric =="
    wait_until 30 loki_has_log || { echo "ERROR: Loki holds no otel-stack-demo log line" >&2; exit 1; }
    echo "== Loki holds otel-stack-demo log line =="
    ;;
5-elastic)
    wait_until 120 es_has_signals || { echo "ERROR: Elasticsearch holds no otel-stack-demo traces/logs/metrics" >&2; exit 1; }
    echo "== Elasticsearch holds otel-stack-demo traces/logs/metrics =="
    ;;
esac

echo "== OK (${STACK}) =="
exit 0
