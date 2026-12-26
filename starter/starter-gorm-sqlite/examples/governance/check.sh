#!/usr/bin/env bash
#
# Smoke test for starter-gorm-sqlite's governance example. Self-contained:
# SQLite is in-process, so there is no docker dependency — the example proves
# timeout/retry, breaker and rate-limit rules take effect and follow live edits
# of their rule files, then self-exits.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 60
grep -q "governance: timeout/retry, breaker and rate-limit hot reload OK" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
echo "== OK =="
exit 0
