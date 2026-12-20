#!/usr/bin/env bash
#
# Smoke test for starter-xxljob. Self-contained: the example starts a mock
# xxl-job admin and drives the executor through its own protocol — no docker
# needed.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 60
for marker in "xxl-job round trip OK:" "kill round trip OK:" "callback shape OK:"; do
    grep -q "${marker}" "${SMOKE_OUT}" || {
        echo "ERROR: expected marker '${marker}' not found in output" >&2
        exit 1
    }
done
echo "== OK =="
