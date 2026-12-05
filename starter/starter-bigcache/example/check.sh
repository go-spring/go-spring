#!/usr/bin/env bash
#
# Smoke test for starter-bigcache. BigCache is purely in-process (including
# Prometheus metrics on the actuator port), so no Docker is required.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 30
echo "== OK =="
