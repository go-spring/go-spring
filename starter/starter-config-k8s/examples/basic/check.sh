#!/usr/bin/env bash
#
# Smoke test for starter-config-k8s. Self-contained: the example starts a mock
# Kubernetes API, imports a ConfigMap from it into a Dync field, dials a
# connection under that config, reuses it, and self-terminates — no cluster
# needed. Verifying a real ConfigMap and its hot reload needs a live cluster:
# apply example/deploy/*.yaml (see README) and `kubectl edit configmap app-config`.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 60
echo "== config conformance =="
bash "$(git rev-parse --show-toplevel)/contrib/conformance/config/check.sh" k8s
echo "== OK =="
exit 0
