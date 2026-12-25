#!/usr/bin/env bash
#
# Tier 1 control-plane smoke: the real-backend checks for the config/registry
# adapters we promise to keep working. Each check is the starter's own
# self-asserting example; this script is only the shared entry point so local
# runs, release checks and CI cannot drift apart.
#
# Usage:
#   bash scripts/check-control-plane.sh [file|nacos|polaris|consul|etcd|e2e-http|namespace|all]
#
# Nacos image:
#   default is 2.4.3 (the examples' compose file).
#   NACOS_IMAGE=nacos/nacos-server:v3.2.2 bash scripts/check-control-plane.sh nacos
#   The compose files pass through NACOS_AUTH_* too; 2.x ignores them.
#
# Polaris:
#   `polaris` runs the same Nacos examples against Polaris's Nacos-compatible
#   API (8848/9848); no Go code changes. Override with POLARIS_IMAGE.
#
# This is deliberately NOT wired into .github/workflows/checks.yml: that gate
# is read-only. The container jobs live in control-plane-smoke.yml.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.." || exit 1

run() {
    local name="$1" script="$2"
    printf '\n== %s ==\n' "${name}"
    bash "${script}"
}

run_file() {
    run config-file starter/starter-config-file/examples/basic/check.sh
}

run_nacos() {
    run nacos-config starter/starter-config-nacos/examples/basic/check.sh
    run nacos-discovery starter/starter-discovery-nacos/examples/basic/check.sh
    run nacos-governance starter/starter-governance-nacos/examples/basic/check.sh
}

run_polaris() {
    # Polaris's Nacos-compatible API lives on the same 8848/9848 pair; the
    # examples' compose file switches image and exposes 8090 for readiness.
    export NACOS_IMAGE="${POLARIS_IMAGE:-polarismesh/polaris-server:v1.19.0-alpha.0-main}"
    run_nacos
}

run_consul() {
    run consul-config starter/starter-config-consul/examples/basic/check.sh
    run consul-discovery starter/starter-discovery-consul/examples/basic/check.sh
    run consul-governance starter/starter-governance-consul/examples/basic/check.sh
}

run_etcd() {
    run etcd-config starter/starter-config-etcd/examples/basic/check.sh
    run etcd-discovery starter/starter-discovery-etcd/examples/basic/check.sh
    run etcd-governance starter/starter-governance-etcd/examples/basic/check.sh
}

run_e2e_http() {
    run e2e-http contrib/conformance/e2e-http/check.sh
}

run_namespace() {
    run discovery-namespace contrib/conformance/discovery/namespace/check.sh
}

case "${1:-all}" in
    file)
        run_file
        ;;
    nacos)
        run_nacos
        ;;
    polaris)
        run_polaris
        ;;
    consul)
        run_consul
        ;;
    etcd)
        run_etcd
        ;;
    e2e-http)
        run_e2e_http
        ;;
    namespace)
        run_namespace
        ;;
    all)
        run_file
        run_nacos
        run_polaris
        run_consul
        run_etcd
        run_e2e_http
        run_namespace
        ;;
    *)
        echo "usage: $0 [file|nacos|polaris|consul|etcd|e2e-http|namespace|all]" >&2
        exit 2
        ;;
esac

echo
echo "control-plane smoke: OK"
