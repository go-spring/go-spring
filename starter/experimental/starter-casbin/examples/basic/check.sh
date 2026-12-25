#!/usr/bin/env bash
#
# Smoke test for starter-casbin. Casbin runs fully in-process against local
# model/policy files, so there is nothing to spin up: just run the example,
# which self-asserts the RBAC decisions and exits non-zero on failure.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 60
echo "== OK =="
exit 0
