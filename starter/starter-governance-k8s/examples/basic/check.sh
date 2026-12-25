#!/usr/bin/env bash
#
# Smoke test for starter-governance-k8s. Needs a reachable cluster and kubectl;
# when either is absent it skips explicitly (the starter's unit tests still run
# with a fake clientset). The example creates/updates the rule ConfigMap and
# asserts the policy flips.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"

if ! command -v kubectl >/dev/null 2>&1; then
    echo "WARNING: kubectl not found — skipping k8s governance smoke"
    exit 0
fi
if ! kubectl cluster-info >/dev/null 2>&1; then
    echo "WARNING: no reachable Kubernetes cluster — skipping k8s governance smoke"
    exit 0
fi

if [ -n "${KUBECONFIG:-}" ]; then
    export GS_SPRING_GOVERNANCE_SOURCE_KUBECONFIG="${KUBECONFIG}"
fi

cleanup() {
    kubectl delete configmap gs-govern-demo-governance -n default --ignore-not-found >/dev/null 2>&1 || true
}
trap cleanup EXIT

smoke_run_go_example 60
echo "== OK =="
exit 0
