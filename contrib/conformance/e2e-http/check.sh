#!/usr/bin/env bash
#
# E2E-02: real registry -> discovery -> loadbalance pick -> real HTTP call.
# Brings up Nacos (or Polaris via NACOS_IMAGE), starts the provider, runs the
# consumer, and asserts it printed the address it actually called.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"

BIN_DIR="$(mktemp -d)"
PROV_LOG="$(mktemp)"
CONS_OUT="$(mktemp)"
PROVIDER_PID=""

smoke_cleanup() {
    if [ -n "${PROVIDER_PID}" ]; then
        kill -TERM "${PROVIDER_PID}" 2>/dev/null || true
        wait "${PROVIDER_PID}" 2>/dev/null || true
    fi
    rm -rf "${BIN_DIR}" "${PROV_LOG}" "${CONS_OUT}"
    rm -f "${SMOKE_OUT:-}" "${SMOKE_BIN:-}"
    [ -z "${SMOKE_COMPOSE_DOWN:-}" ] || compose down -v >/dev/null 2>&1 || true
}
trap smoke_cleanup EXIT

smoke_require_docker -f docker-compose.yml
compose up -d

echo "== waiting for the service to be ready =="
for _ in $(seq 1 90); do
    if curl -fsS "http://127.0.0.1:8848/nacos/v1/console/health/readiness" >/dev/null 2>&1; then
        break
    fi
    if curl -fsS "http://127.0.0.1:8848/nacos/v3/admin/core/state" >/dev/null 2>&1; then
        break
    fi
    # Polaris (Nacos protocol compatible) exposes its OpenAPI on 8090.
    if curl -fsS "http://127.0.0.1:8090/" >/dev/null 2>&1; then
        break
    fi
    sleep 1
done

go build -o "${BIN_DIR}/provider" ./provider
go build -o "${BIN_DIR}/consumer" ./consumer

echo "== provider boot =="
( cd provider && exec "${BIN_DIR}/provider" >"${PROV_LOG}" 2>&1 ) &
PROVIDER_PID=$!
for _ in $(seq 1 60); do
    if grep -q "register instance success" "${PROV_LOG}" 2>/dev/null; then
        break
    fi
    sleep 0.5
done
if ! grep -q "register instance success" "${PROV_LOG}"; then
    echo "FAIL: provider did not register" >&2
    cat "${PROV_LOG}" >&2
    exit 1
fi

echo "== consumer: resolve -> pick -> call =="
( cd consumer && "${BIN_DIR}/consumer" >"${CONS_OUT}" 2>&1 )
cat "${CONS_OUT}"
if ! grep -q "CALLED addr=" "${CONS_OUT}"; then
    echo "FAIL: consumer did not complete a real call" >&2
    exit 1
fi

echo "== OK =="
