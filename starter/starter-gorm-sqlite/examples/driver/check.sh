#!/usr/bin/env bash
#
# Smoke test for the Driver example. Self-contained: SQLite is in-process,
# so there is no docker dependency — the driver installs a gorm plugin and
# the example self-asserts that it changed the inserted row.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 60
grep -q "Driver example OK:" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
echo "== OK =="
exit 0
