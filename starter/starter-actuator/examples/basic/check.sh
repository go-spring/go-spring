#!/usr/bin/env bash
#
# Smoke test for starter-actuator. Runs the example, which self-asserts the
# /health, /readiness, and /info endpoints and exits non-zero on failure. No
# external services are required — the example registers an in-process health
# indicator to exercise the readiness aggregation.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 40
echo "== OK =="
exit 0
