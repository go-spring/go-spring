#!/usr/bin/env bash
#
# Namespace isolation on the discovery side: a provider registered into
# namespace A must be invisible to a consumer configured for namespace B.
# Brings up Nacos, reuses the discovery/provider and discovery/consumer probes
# with per-run conf directories, and asserts FOUND vs NOT_FOUND.
#
# Nacos 3.2+ and Polaris (Nacos protocol compatible) have no v1 console
# namespace API, so the case is skipped there rather than faked with two
# servers or two groups.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"

NS_A="gs-disc-ns-a"
NS_B="gs-disc-ns-b"
BIN_DIR="$(mktemp -d)"
WORK_DIR="$(mktemp -d)"
PROV_LOG="$(mktemp)"
FOUND_LOG="$(mktemp)"
MISS_LOG="$(mktemp)"
PROVIDER_PID=""

smoke_cleanup() {
    if [ -n "${PROVIDER_PID}" ]; then
        kill -TERM "${PROVIDER_PID}" 2>/dev/null || true
        wait "${PROVIDER_PID}" 2>/dev/null || true
    fi
    for ns in "${NS_A}" "${NS_B}"; do
        curl -fsS -X DELETE \
            "http://127.0.0.1:8848/nacos/v1/console/namespaces?namespaceId=${ns}" >/dev/null 2>&1 || true
    done
    rm -rf "${BIN_DIR}" "${WORK_DIR}" "${PROV_LOG}" "${FOUND_LOG}" "${MISS_LOG}"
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
    if curl -fsS "http://127.0.0.1:8090/" >/dev/null 2>&1; then
        break
    fi
    sleep 1
done

if ! curl -fsS "http://127.0.0.1:8848/nacos/v1/console/namespaces" >/dev/null 2>&1; then
    echo "== SKIP: backend has no v1 console namespace API =="
    exit 0
fi

echo "== namespaces =="
for ns in "${NS_A}" "${NS_B}"; do
    curl -fsS -X DELETE "http://127.0.0.1:8848/nacos/v1/console/namespaces?namespaceId=${ns}" >/dev/null 2>&1 || true
    created="$(curl -fsS -X POST "http://127.0.0.1:8848/nacos/v1/console/namespaces" \
        -d "customNamespaceId=${ns}&namespaceName=${ns}&namespaceDesc=conformance")"
    if [ "${created}" != "true" ]; then
        echo "FAIL: could not create namespace ${ns}: ${created}" >&2
        exit 1
    fi
done

go build -o "${BIN_DIR}/provider" ../provider
go build -o "${BIN_DIR}/consumer" ../consumer

mkdir -p "${WORK_DIR}/provider/conf" "${WORK_DIR}/a/conf" "${WORK_DIR}/b/conf"
cat >"${WORK_DIR}/provider/conf/app.properties" <<EOF
spring.app.name=discovery-ns-provider
spring.http.server.enabled=false
spring.discovery.main.backend=nacos
spring.discovery.main.server=127.0.0.1:8848
spring.discovery.main.namespace=${NS_A}
spring.registration.service-name=orders
spring.registration.addr=127.0.0.1:8083
EOF
for side in a b; do
    ns="$([ "${side}" = a ] && echo "${NS_A}" || echo "${NS_B}")"
    cat >"${WORK_DIR}/${side}/conf/app.properties" <<EOF
spring.app.name=discovery-ns-consumer-${side}
spring.http.server.enabled=false
spring.discovery.main.backend=nacos
spring.discovery.main.server=127.0.0.1:8848
spring.discovery.main.namespace=${ns}
EOF
done

echo "== provider registers into namespace A =="
( cd "${WORK_DIR}/provider" && exec "${BIN_DIR}/provider" >"${PROV_LOG}" 2>&1 ) &
PROVIDER_PID=$!
for _ in $(seq 1 60); do
    grep -q "register instance success" "${PROV_LOG}" 2>/dev/null && break
    sleep 0.5
done
if ! grep -q "register instance success" "${PROV_LOG}"; then
    echo "FAIL: provider did not register" >&2
    cat "${PROV_LOG}" >&2
    exit 1
fi

echo "== consumer in namespace A sees it =="
( cd "${WORK_DIR}/a" && "${BIN_DIR}/consumer" >"${FOUND_LOG}" 2>&1 )
cat "${FOUND_LOG}"
if ! grep -q "FOUND addr=127.0.0.1:8083" "${FOUND_LOG}"; then
    echo "FAIL: consumer in namespace A did not see the provider" >&2
    exit 1
fi

echo "== consumer in namespace B does not =="
if ( cd "${WORK_DIR}/b" && "${BIN_DIR}/consumer" >"${MISS_LOG}" 2>&1 ); then
    echo "FAIL: consumer in namespace B resolved a provider from namespace A" >&2
    cat "${MISS_LOG}" >&2
    exit 1
fi
if ! grep -q "NOT_FOUND" "${MISS_LOG}"; then
    echo "FAIL: consumer in namespace B failed for the wrong reason" >&2
    cat "${MISS_LOG}" >&2
    exit 1
fi

echo "== OK =="
