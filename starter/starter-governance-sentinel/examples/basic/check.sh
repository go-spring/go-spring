#!/usr/bin/env bash
#
# Smoke test for the resilience seams added on top of the stdlib abstraction.
# The example exercises the client Dialer seam (circuit breaking) and a composed
# rate-limit + breaker + retry policy over a RoundTripper, both carried by the
# sentinel driver. It self-asserts and exits non-zero on failure, so no external
# services (or docker) are required.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 30
grep -q "SMOKE OK" "${SMOKE_OUT}" || { echo "ERROR: expected success marker not found in output" >&2; exit 1; }
echo "== OK =="
exit 0
