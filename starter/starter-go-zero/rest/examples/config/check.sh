#!/usr/bin/env bash
#
# Smoke test for starter-go-zero/rest configuration. The example self-asserts
# the native RestConf fields (MaxBytes) and the native run option (custom 404),
# then exits non-zero on failure. No external service is needed.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 40
echo "== OK =="
