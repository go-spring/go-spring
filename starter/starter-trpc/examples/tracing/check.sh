#!/usr/bin/env bash
#
# Smoke test for the tracing example. Runs the example, which starts an
# in-process OTLP/gRPC receiver, makes two traced calls and asserts the
# observed spans; check.sh also requires a log line in the output.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 40
if ! grep -q "^tracing: a trace holds" "${SMOKE_OUT}"; then
    echo "FAIL: the example did not assert its collected trace" >&2
    exit 1
fi
grep -qE '\|\|msg=|\[INFO\]' "${SMOKE_OUT}" || { echo "ERROR: no log line in output" >&2; exit 1; }
echo "== OK =="
