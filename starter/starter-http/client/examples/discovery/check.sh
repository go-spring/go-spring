#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 60
grep -q "discovery+LB OK:" "${SMOKE_OUT}" || {
    echo "ERROR: expected discovery marker not found in output" >&2
    exit 1
}
echo "== OK =="
