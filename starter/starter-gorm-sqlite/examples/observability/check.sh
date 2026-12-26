#!/usr/bin/env bash
#
# Smoke test for the starter-gorm-sqlite observability example. Self-contained:
# SQLite is in-process, traces go to stdout and /metrics is scraped in the
# process. The example self-asserts the db operation metric and the pool Stats.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 60
grep -qE '_app_[a-z0-9_]+_access' "${SMOKE_OUT}" || {
    echo "ERROR: no access log line in output" >&2
    exit 1
}
grep -q "observability OK:" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
grep -qF '"Key":"db.system","Value":{"Type":"STRING","Value":"sqlite"}' "${SMOKE_OUT}" || {
    echo "ERROR: expected a GORM span with db.system=sqlite in trace output" >&2
    exit 1
}
echo "== OK =="
exit 0
