#!/usr/bin/env bash
#
# Shared config boundary conformance: one probe binary and one script for every
# config backend, selected by the backend name argument. The caller (the
# starter's examples/basic/check.sh) has already started the backend, except
# apollo and k8s (whose mock servers this script starts) and file (no server).
#
# Usage: check.sh <apollo|consul|etcd|file|k8s|nacos|vault>
set -euo pipefail
ROOT="$(git rev-parse --show-toplevel)"
cd "${ROOT}/contrib/conformance/config"
source "${ROOT}/scripts/smoke/lib.sh"

BACKEND="${1:?usage: check.sh <apollo|consul|etcd|file|k8s|nacos|vault>}"
export VAULT_TOKEN="${VAULT_TOKEN:-root}"

BIN_DIR="$(mktemp -d)"
WORK_DIR="$(mktemp -d)"
REQ_DIR="$(mktemp -d)"
LOG="$(mktemp)"
MOCK_LOG="$(mktemp)"
PROBE_PID=""
MOCK_PID=""
NS_CREATED=()

cleanup() {
    for pid in "${PROBE_PID}" "${MOCK_PID}"; do
        [ -z "${pid}" ] || kill -TERM "${pid}" 2>/dev/null || true
        [ -z "${pid}" ] || wait "${pid}" 2>/dev/null || true
    done
    if [ "${BACKEND}" = nacos ]; then
        for ns in "${NS_CREATED[@]:-}"; do
            [ -z "${ns}" ] || curl -fsS -X DELETE \
                "http://127.0.0.1:8848/nacos/v1/console/namespaces?namespaceId=${ns}" >/dev/null 2>&1 || true
        done
    fi
    rm -rf "${BIN_DIR}" "${WORK_DIR}" "${REQ_DIR}" "${LOG}" "${MOCK_LOG}"
}
trap cleanup EXIT

go build -o "${BIN_DIR}/probe" ./probe
go build -o "${BIN_DIR}/publish" ./publish
go build -o "${BIN_DIR}/mock-apollo" ./mock-apollo
go build -o "${BIN_DIR}/mock-k8s" ./mock-k8s

pub() { "${BIN_DIR}/publish" "${BACKEND}" "$@"; }

# K is the document key under test; MISSING is the import source for a key
# that does not exist (the required-missing startup case).
case "${BACKEND}" in
    apollo)
        MISSING="apollo:127.0.0.1:18080/does-not-exist?appId=demo&format=properties"
        IMPORT="optional:apollo:127.0.0.1:18080/application?appId=demo&format=properties"
        K="application"
        "${BIN_DIR}/mock-apollo" >"${MOCK_LOG}" 2>&1 &
        MOCK_PID=$!
        smoke_wait_http "http://127.0.0.1:18080/services/config" 10
        ;;
    consul)
        MISSING="consul:127.0.0.1:8500/does-not-exist?format=properties"
        IMPORT="optional:consul:127.0.0.1:8500/gs-conf-probe?format=properties"
        K="gs-conf-probe"
        ;;
    etcd)
        MISSING="etcd:127.0.0.1:2379/does-not-exist?format=properties"
        IMPORT="optional:etcd:127.0.0.1:2379/gs-conf-probe?format=properties"
        K="gs-conf-probe"
        ;;
    file)
        K="${WORK_DIR}/mount/application.properties"
        mkdir -p "${WORK_DIR}/mount"
        MISSING="file-watch:${WORK_DIR}/does-not-exist.properties"
        IMPORT="optional:file-watch:${K}"
        ;;
    k8s)
        K="app-config"
        KUBECONFIG_FILE="${WORK_DIR}/kubeconfig"
        cat >"${KUBECONFIG_FILE}" <<EOF
apiVersion: v1
kind: Config
clusters:
- name: mock
  cluster:
    server: http://127.0.0.1:18081
contexts:
- name: mock
  context:
    cluster: mock
    user: mock
current-context: mock
users:
- name: mock
  user: {}
EOF
        MISSING="k8s:configmap/does-not-exist?namespace=default&key=application.properties&format=properties&kubeconfig=${KUBECONFIG_FILE}"
        IMPORT="optional:k8s:configmap/app-config?namespace=default&key=application.properties&format=properties&kubeconfig=${KUBECONFIG_FILE}"
        "${BIN_DIR}/mock-k8s" >"${MOCK_LOG}" 2>&1 &
        MOCK_PID=$!
        smoke_wait_http "http://127.0.0.1:18081/api/v1/namespaces/default/configmaps" 10
        ;;
    nacos)
        MISSING="nacos:127.0.0.1:8848/does-not-exist?group=DEFAULT_GROUP&format=properties"
        IMPORT="optional:nacos:127.0.0.1:8848/gs-conf-probe?group=DEFAULT_GROUP&format=properties"
        K="gs-conf-probe"
        ;;
    vault)
        MISSING="vault:127.0.0.1:8200/secret/does-not-exist?kvVersion=2&key=application.properties&format=properties&pollMs=500"
        IMPORT="optional:vault:127.0.0.1:8200/secret/gs-conf-probe?kvVersion=2&key=application.properties&format=properties&pollMs=500"
        K="gs-conf-probe"
        ;;
    *)
        echo "unknown backend: ${BACKEND}" >&2
        exit 2
        ;;
esac

mkdir -p "${WORK_DIR}/conf"
cat >"${WORK_DIR}/conf/app.properties" <<EOF
spring.app.name=config-conformance

# Optional: the probe starts with the default and fills in once the document is
# published.
spring.config.import=${IMPORT}
EOF

start_probe() {
    : >"${LOG}"
    if [ "${1:-}" = "--env" ]; then
        local kv="$2"
        shift 2
        ( cd "${WORK_DIR}" && exec env "${kv}" "${BIN_DIR}/probe" "$@" ) >>"${LOG}" 2>&1 &
    else
        ( cd "${WORK_DIR}" && exec "${BIN_DIR}/probe" "$@" ) >>"${LOG}" 2>&1 &
    fi
    PROBE_PID=$!
    for _ in $(seq 1 40); do
        if grep -q 'VALUE=' "${LOG}" 2>/dev/null; then
            return 0
        fi
        sleep 0.5
    done
    echo "ERROR: probe did not start" >&2
    tail -40 "${LOG}" >&2
    return 1
}

stop_probe() {
    if [ -n "${PROBE_PID}" ]; then
        kill -TERM "${PROBE_PID}" 2>/dev/null || true
        wait "${PROBE_PID}" 2>/dev/null || true
        PROBE_PID=""
    fi
}

wait_value() {
    local want="$1"
    for _ in $(seq 1 60); do
        if grep -q "VALUE=${want}" "${LOG}" 2>/dev/null; then
            return 0
        fi
        sleep 0.5
    done
    echo "ERROR: VALUE=${want} not observed" >&2
    tail -40 "${LOG}" >&2
    return 1
}

assert_last_value() {
    local want="$1" last
    last="$(grep 'VALUE=' "${LOG}" | tail -1 || true)"
    if [ "${last}" != "VALUE=${want}" ]; then
        echo "ERROR: last value ${last}, want VALUE=${want}" >&2
        tail -40 "${LOG}" >&2
        return 1
    fi
}

echo "== config conformance (${BACKEND}): invalid content keeps last good =="
start_probe
wait_value 0
# Give the provider's listener a moment to finish installing before the first
# publish; otherwise the change can race the subscription.
sleep 1
pub set "${K}" 'demo.message=42'
wait_value 42
pub set "${K}" 'demo.message=oops'
for _ in $(seq 1 20); do
    grep -q 'property refresh failed' "${LOG}" && break
    sleep 0.5
done
grep -q 'property refresh failed' "${LOG}"
sleep 1
assert_last_value 42

echo "== config conformance (${BACKEND}): delete optional -> default =="
pub delete "${K}"
wait_value 0
grep -qE 'skip.*optional' "${LOG}"
stop_probe

if [ "${BACKEND}" = nacos ]; then
    echo "== config conformance (nacos): restart -> reconnect =="
    start_probe
    wait_value 0
    pub set "${K}" 'demo.message=100'
    wait_value 100
    docker restart starter-nacos-config >/dev/null
    smoke_wait_http "http://127.0.0.1:8848/nacos/v1/console/health/readiness http://127.0.0.1:8848/nacos/v3/admin/core/state http://127.0.0.1:8090/" 90
    pub set "${K}" 'demo.message=101'
    wait_value 101
    stop_probe
else
    pub set "${K}" 'demo.message=100'
fi

echo "== config conformance (${BACKEND}): CLI overrides remote =="
start_probe -Ddemo.message=7
wait_value 7
stop_probe

echo "== config conformance (${BACKEND}): env overrides remote =="
start_probe --env GS_DEMO_MESSAGE=8
wait_value 8
stop_probe

echo "== config conformance (${BACKEND}): required missing fails startup =="
mkdir -p "${REQ_DIR}/conf"
cat >"${REQ_DIR}/conf/app.properties" <<EOF
spring.app.name=config-conformance-required
spring.config.import=${MISSING}
EOF
REQ_LOG="$(mktemp)"
( cd "${REQ_DIR}" && "${BIN_DIR}/probe" >"${REQ_LOG}" 2>&1 ) &
REQ_PID=$!
rc=0
for _ in $(seq 1 30); do
    if ! kill -0 "${REQ_PID}" 2>/dev/null; then
        wait "${REQ_PID}" || rc=$?
        break
    fi
    sleep 0.5
done
if kill -0 "${REQ_PID}" 2>/dev/null; then
    kill -9 "${REQ_PID}" 2>/dev/null || true
    echo "ERROR: required-missing probe did not fail" >&2
    tail -30 "${REQ_LOG}" >&2
    rm -f "${REQ_LOG}"
    exit 1
fi
if [ "${rc}" -eq 0 ]; then
    echo "ERROR: required-missing probe exited 0" >&2
    tail -30 "${REQ_LOG}" >&2
    rm -f "${REQ_LOG}"
    exit 1
fi
rm -f "${REQ_LOG}"

if [ "${BACKEND}" = nacos ]; then
    # Namespace isolation needs the v1 console namespace API. Nacos 2.x has it;
    # Nacos 3.2+ and Polaris (Nacos protocol compatible) do not, so the case is
    # skipped there instead of being faked with two servers or two groups.
    if curl -fsS "http://127.0.0.1:8848/nacos/v1/console/namespaces" >/dev/null 2>&1; then
        echo "== config conformance (nacos): namespace isolation =="
        NS_A="gs-conf-ns-a"
        NS_B="gs-conf-ns-b"
        for ns in "${NS_A}" "${NS_B}"; do
            # A leftover namespace from an aborted run would make the create return
            # false; drop it first so the run starts from a known state.
            curl -fsS -X DELETE "http://127.0.0.1:8848/nacos/v1/console/namespaces?namespaceId=${ns}" >/dev/null 2>&1 || true
            created="$(curl -fsS -X POST "http://127.0.0.1:8848/nacos/v1/console/namespaces" \
                -d "customNamespaceId=${ns}&namespaceName=${ns}&namespaceDesc=conformance")"
            if [ "${created}" != "true" ]; then
                echo "ERROR: could not create namespace ${ns}: ${created}" >&2
                exit 1
            fi
            NS_CREATED+=("${ns}")
        done

        "${BIN_DIR}/publish" nacos --namespace "${NS_A}" set gs-conf-ns 'demo.message=11'
        "${BIN_DIR}/publish" nacos --namespace "${NS_B}" set gs-conf-ns 'demo.message=22'

        NS_DIR="$(mktemp -d)"
        for side in a b; do
            ns="gs-conf-ns-${side}"
            value=$([ "${side}" = a ] && echo 11 || echo 22)
            other=$([ "${side}" = a ] && echo 22 || echo 11)
            mkdir -p "${NS_DIR}/${side}/conf"
            cat >"${NS_DIR}/${side}/conf/app.properties" <<EOF
spring.app.name=ns-conformance-${side}
spring.config.import=optional:nacos:127.0.0.1:8848/gs-conf-ns?group=DEFAULT_GROUP&namespace=${ns}&format=properties
EOF
            : >"${LOG}"
            ( cd "${NS_DIR}/${side}" && exec "${BIN_DIR}/probe" ) >>"${LOG}" 2>&1 &
            probe_pid=$!
            for _ in $(seq 1 40); do
                grep -q 'VALUE=' "${LOG}" 2>/dev/null && break
                sleep 0.5
            done
            wait_value "${value}"
            if grep -q "VALUE=${other}" "${LOG}"; then
                echo "ERROR: namespace ${ns} leaked VALUE=${other}" >&2
                tail -40 "${LOG}" >&2
                exit 1
            fi
            kill -TERM "${probe_pid}" 2>/dev/null || true
            wait "${probe_pid}" 2>/dev/null || true
        done
        rm -rf "${NS_DIR}"
    else
        echo "== config conformance (nacos): namespace isolation skipped (backend has no v1 console namespace API) =="
    fi
fi

echo "== config conformance (${BACKEND}): OK =="
