#!/usr/bin/env bash
#
# Smoke test for the security example. It drives a hand-written net/http shell
# over a fixed token table and self-asserts the TokenValidator seam, context
# propagation, the route gate, the method-level Require decorator, and the
# shared parsing/CSRF helpers; it exits non-zero on any mismatch. No external
# services are required.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"

smoke_run_go_example 60
grep -q "security example ok" "${SMOKE_OUT}"
