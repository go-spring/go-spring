#!/usr/bin/env bash
#
# Smoke test for starter-webhook. Self-contained: the example starts its own
# HTTP receiver, sends a notification through the starter, asserts the
# payload, and self-exits. No docker involved.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 60
grep -q "Webhook delivered:" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
echo "== OK =="
exit 0
