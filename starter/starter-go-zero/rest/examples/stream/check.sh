#!/usr/bin/env bash
#
# Smoke test for starter-go-zero/rest streaming. The example serves three
# server-sent events and asserts they arrive one by one rather than buffered,
# then exits non-zero on failure. No external service is needed.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 40

if ! grep -q "SMOKE OK" "${SMOKE_OUT}"; then
    echo "ERROR: the example exited before reaching its final assertion" >&2
    exit 1
fi
echo "== OK =="
