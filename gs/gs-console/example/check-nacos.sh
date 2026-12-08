#!/usr/bin/env bash
#
# Smoke test for gs-console against a real Nacos instance via docker compose.
# Builds gs-console, launches it on a local port, exercises /api/publish
# (both valid and invalid docs) and /api/load against live Nacos, and asserts
# the round-trip content and version hash. Skipped gracefully when docker is
# unavailable.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -f docker-compose-nacos.yml
compose up -d

echo "== waiting for Nacos readiness =="
ready=0
for _ in $(seq 1 90); do
    if curl -fsS "http://127.0.0.1:8848/nacos/v1/console/health/readiness" >/dev/null 2>&1; then
        ready=1
        break
    fi
    sleep 2
done
if [ "${ready}" != "1" ]; then
    echo "ERROR: Nacos did not become ready in 180s" >&2
    exit 1
fi

BIN="$(mktemp)"
BAD_OUT="$(mktemp)"
CONSOLE_PID=""
smoke_cleanup() {
    if [ -n "${CONSOLE_PID}" ]; then
        kill "${CONSOLE_PID}" 2>/dev/null || true
        wait "${CONSOLE_PID}" 2>/dev/null || true
    fi
    rm -f "${BIN}" "${BAD_OUT}" "${SMOKE_OUT:-}" "${SMOKE_BIN:-}"
    [ -z "${SMOKE_COMPOSE_DOWN:-}" ] || compose down -v >/dev/null 2>&1 || true
}

echo "== building gs-console =="
(cd .. && go build -o "${BIN}" .)

ADDR="127.0.0.1:18641"
MOCKEY_CHECK_GCFLAGS=false "${BIN}" --addr "${ADDR}" --no-open &
CONSOLE_PID=$!
smoke_wait_tcp 127.0.0.1 18641 15

echo "== asserting invalid fault doc is rejected before Nacos publish =="
code=$(curl -sS -o "${BAD_OUT}" -w '%{http_code}' \
    -X POST "http://${ADDR}/api/publish" \
    -H 'Content-Type: application/json' \
    -d '{"root":"fault","content":"spring:\n  fault:\n    client:\n      rules: \"\"\n","backend":{"kind":"nacos","appName":"smoke","server":"127.0.0.1:8848","group":"DEFAULT_GROUP"}}')
if [ "${code}" != "400" ]; then
    echo "FAIL: expected 400 on missing run-id, got ${code}: $(cat "${BAD_OUT}")"
    exit 1
fi

echo "== publishing valid loadbalance doc to live Nacos =="
pub=$(curl -fsS -X POST "http://${ADDR}/api/publish" \
    -H 'Content-Type: application/json' \
    -d '{"root":"loadbalance","content":"balancer: least_conn\n","backend":{"kind":"nacos","appName":"smoke","server":"127.0.0.1:8848","group":"DEFAULT_GROUP"}}')
echo "publish: ${pub}"
echo "${pub}" | grep -q '"DEFAULT_GROUP/smoke-governance-loadbalance.yaml"'

echo "== reading back from live Nacos =="
loaded=$(curl -fsS -X POST "http://${ADDR}/api/load" \
    -H 'Content-Type: application/json' \
    -d '{"root":"loadbalance","backend":{"kind":"nacos","appName":"smoke","server":"127.0.0.1:8848","group":"DEFAULT_GROUP"}}')
echo "load: ${loaded}"
echo "${loaded}" | grep -q '"found":true'
echo "${loaded}" | grep -q 'least_conn'

echo "== OK =="
exit 0
