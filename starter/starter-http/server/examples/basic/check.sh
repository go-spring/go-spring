#!/usr/bin/env bash
#
# Smoke test for the starter-http/server example. A static token validator stands
# in for an identity provider, so no external service is needed; the example
# self-asserts every security gate (missing/invalid tokens are rejected, a valid
# token authenticates, the admin authority gates /admin, CSRF guards /session)
# and exits non-zero on failure.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 30
echo "== OK =="
exit 0
