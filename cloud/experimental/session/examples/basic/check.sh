#!/usr/bin/env bash
#
# Smoke test for the session example. It brings up the example's gs application,
# which drives the Manager middleware over the in-process Memory store and
# self-asserts lazy allocation, login id rotation, typed attributes, logout
# invalidation, and idle expiry; it exits non-zero on any mismatch. No external
# services are required.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"

rc=0
smoke_run_go_example 60 || rc=$?
# gs.Run returns (exit code 0) even when bean wiring fails at startup, so gate
# on the example's success marker rather than the exit code alone.
if [ "${rc}" -ne 0 ] || ! grep -q "session example ok" "${SMOKE_OUT}"; then
    echo "smoke test FAILED" >&2
    exit 1
fi
echo "== OK =="
exit 0
