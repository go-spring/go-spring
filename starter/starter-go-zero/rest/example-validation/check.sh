#!/usr/bin/env bash
#
# Smoke test for starter-go-zero/rest validation. The example runs a real
# server, sends valid and invalid requests, asserts the status codes and the
# handler-call counter, and exits non-zero on failure. No external service is
# needed.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 40
echo "== OK =="
