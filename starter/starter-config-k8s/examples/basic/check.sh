#!/usr/bin/env bash
#
# Smoke test for starter-config-k8s. Boots the example, which proves the starter
# wires into a Go-Spring app: the import is "optional:", so outside a cluster
# the read is skipped, the bound field shows its default, and the app
# self-terminates — a clean exit means the wiring is sound. Verifying a real
# ConfigMap read and its hot reload needs a live cluster: apply
# example/deploy/*.yaml (see README) and `kubectl edit configmap app-config`.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 60
echo "== OK =="
exit 0
