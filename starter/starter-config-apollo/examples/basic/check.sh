#!/usr/bin/env bash
#
# Smoke test for starter-config-apollo. Self-contained: the example starts a
# mock Apollo config service, imports the starter, and asserts the remote
# property cold-loads into a Dync field and then hot-reloads after a publish —
# no docker needed.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 60
echo "== config conformance =="
bash "$(git rev-parse --show-toplevel)/contrib/conformance/config/check.sh" apollo
echo "== OK =="
exit 0
