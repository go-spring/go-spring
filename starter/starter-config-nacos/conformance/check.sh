#!/usr/bin/env bash
#
# Component-level config conformance: the semantics the happy-path example
# does not assert. The parent check.sh has already started Nacos (2.x/3.x) or
# Polaris with its Nacos-compatible API on 127.0.0.1:8848.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"

# Not a standalone smoke: without the backend the parent started there is
# nothing to assert against, so say so instead of failing on a connection.
if ! curl -fsS "http://127.0.0.1:8848/nacos/v1/console/health/readiness" >/dev/null 2>&1 \
    && ! curl -fsS "http://127.0.0.1:8090/" >/dev/null 2>&1; then
    echo "WARNING: no config backend on 127.0.0.1:8848 — skipping (run examples/basic/check.sh)"
    exit 0
fi

BIN_DIR="$(mktemp -d)"
LOG="$(mktemp)"
PROBE_PID=""
REQ_DIR=""
NS_DIR=""
NS_CREATED=()

cleanup() {
    if [ -n "${PROBE_PID}" ]; then
        kill -TERM "${PROBE_PID}" 2>/dev/null || true
        wait "${PROBE_PID}" 2>/dev/null || true
    fi
    for ns in "${NS_CREATED[@]:-}"; do
        [ -z "${ns}" ] || curl -fsS -X DELETE \
            "http://127.0.0.1:8848/nacos/v1/console/namespaces?namespaceId=${ns}" >/dev/null 2>&1 || true
    done
    [ -z "${REQ_DIR}" ] || rm -rf "${REQ_DIR}"
    [ -z "${NS_DIR}" ] || rm -rf "${NS_DIR}"
    rm -rf "${BIN_DIR}" "${LOG}"
}
trap cleanup EXIT

go build -o "${BIN_DIR}/probe" .
go build -o "${BIN_DIR}/publish" ./publish

pub() { "${BIN_DIR}/publish" "$@"; }

start_probe() {
    : >"${LOG}"
    if [ "${1:-}" = "--env" ]; then
        local kv="$2"
        shift 2
        env "${kv}" "${BIN_DIR}/probe" "$@" >>"${LOG}" 2>&1 &
    else
        "${BIN_DIR}/probe" "$@" >>"${LOG}" 2>&1 &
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

echo "== config conformance: invalid content keeps last good =="
start_probe
wait_value 0
# Give the provider's listener a moment to finish installing before the first
# publish; otherwise the change can race the subscription.
sleep 1
pub gs-conf-probe 'demo.message=42'
wait_value 42
pub gs-conf-probe 'demo.message=oops'
for _ in $(seq 1 20); do
    grep -q 'property refresh failed' "${LOG}" && break
    sleep 0.5
done
grep -q 'property refresh failed' "${LOG}"
sleep 1
assert_last_value 42

echo "== config conformance: delete optional -> default =="
pub delete gs-conf-probe
wait_value 0
grep -q 'skip optional config is empty' "${LOG}"

echo "== config conformance: restart -> reconnect =="
pub gs-conf-probe 'demo.message=100'
wait_value 100
docker restart starter-nacos-config >/dev/null
smoke_wait_http "http://127.0.0.1:8848/nacos/v1/console/health/readiness http://127.0.0.1:8848/nacos/v3/admin/core/state http://127.0.0.1:8090/" 90
pub gs-conf-probe 'demo.message=101'
wait_value 101
stop_probe

echo "== config conformance: CLI overrides remote =="
start_probe -Ddemo.message=7
wait_value 7
stop_probe

echo "== config conformance: env overrides remote =="
start_probe --env GS_DEMO_MESSAGE=8
wait_value 8
stop_probe

echo "== config conformance: required missing fails startup =="
REQ_DIR="$(mktemp -d)"
mkdir -p "${REQ_DIR}/conf"
cat >"${REQ_DIR}/conf/app.properties" <<'EOF'
spring.app.name=config-conformance-required
spring.config.import=nacos:127.0.0.1:8848/does-not-exist?group=DEFAULT_GROUP&format=properties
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

# Namespace isolation needs the v1 console namespace API. Nacos 2.x has it;
# Nacos 3.2+ and Polaris (Nacos protocol compatible) do not, so the case is
# skipped there instead of being faked with two servers or two groups.
if curl -fsS "http://127.0.0.1:8848/nacos/v1/console/namespaces" >/dev/null 2>&1; then
    echo "== config conformance: namespace isolation =="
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

    pub --namespace "${NS_A}" gs-conf-ns 'demo.message=11'
    pub --namespace "${NS_B}" gs-conf-ns 'demo.message=22'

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
else
    echo "== config conformance: namespace isolation skipped (backend has no v1 console namespace API) =="
fi

echo "== config conformance: OK =="
