#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d mailhog
smoke_wait_http http://127.0.0.1:8025/ 60
sleep 2
smoke_run_go_example 40
grep -q "SMOKE OK" "${SMOKE_OUT}" || { echo "ERROR: expected success marker not found in output" >&2; exit 1; }
echo "== OK =="
