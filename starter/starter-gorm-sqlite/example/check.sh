#!/usr/bin/env bash
#
# Smoke test for starter-gorm-sqlite. Self-contained: SQLite is in-process, so
# there is no docker dependency — the example runs a migrate/CRUD/transaction
# round trip against an in-memory database and self-exits.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 60
grep -q "SQLite round trip OK:" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
echo "== OK =="
exit 0
