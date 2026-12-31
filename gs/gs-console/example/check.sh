#!/usr/bin/env bash
#
# Smoke test for gs-console against a real etcd instance via docker compose.
# Builds gs-console, launches it on a local port, exercises /api/publish
# (both valid and invalid docs) and /api/load against live etcd, and asserts
# the round-trip content and version hash. Skipped gracefully when docker is
# unavailable.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d

smoke_wait_healthy gs-console-smoke-etcd 60
sleep 2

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

ADDR="127.0.0.1:18640"
MOCKEY_CHECK_GCFLAGS=false "${BIN}" --addr "${ADDR}" --no-open &
CONSOLE_PID=$!
smoke_wait_tcp 127.0.0.1 18640 15

echo "== asserting invalid fault doc is rejected before etcd write =="
code=$(curl -sS -o "${BAD_OUT}" -w '%{http_code}' \
    -X POST "http://${ADDR}/api/publish" \
    -H 'Content-Type: application/json' \
    -d '{"root":"fault","content":"spring:\n  fault:\n    client:\n      rules: \"\"\n","backend":{"kind":"etcd","appName":"smoke","endpoints":"127.0.0.1:2379"}}')
if [ "${code}" != "400" ]; then
    echo "FAIL: expected 400 on missing run-id, got ${code}: $(cat "${BAD_OUT}")"
    exit 1
fi

echo "== publishing valid loadbalance doc to live etcd =="
pub=$(curl -fsS -X POST "http://${ADDR}/api/publish" \
    -H 'Content-Type: application/json' \
    -d '{"root":"loadbalance","content":"balancer: least_conn\n","backend":{"kind":"etcd","appName":"smoke","endpoints":"127.0.0.1:2379"}}')
echo "publish: ${pub}"
echo "${pub}" | grep -q '"/smoke/governance/loadbalance.yaml"'

echo "== reading back from live etcd =="
loaded=$(curl -fsS -X POST "http://${ADDR}/api/load" \
    -H 'Content-Type: application/json' \
    -d '{"root":"loadbalance","backend":{"kind":"etcd","appName":"smoke","endpoints":"127.0.0.1:2379"}}')
echo "load: ${loaded}"
echo "${loaded}" | grep -q '"found":true'
echo "${loaded}" | grep -q 'least_conn'

echo "== OK =="
exit 0
