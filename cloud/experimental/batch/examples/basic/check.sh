#!/usr/bin/env bash
#
# Smoke test for cloud/experimental/batch + starter-batch-redis. Brings up a local Redis
# via docker compose, then runs the example TWICE against the same Redis:
#
#   PHASE=1 crashes (os.Exit) once ~half the items have committed — expected to
#           exit non-zero, leaving committed chunks + checkpoint durable in Redis.
#   PHASE=2 resumes the same job instance from the checkpoint and finishes,
#           self-asserting every item was written exactly once and printing the
#           success marker.
#
# Skipped gracefully when docker is unavailable.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d

smoke_wait_tcp 127.0.0.1 6379

# ---- PHASE 1: expected to crash (non-zero exit) --------------------------
echo "=== PHASE 1: run until mid-run crash ==="
rc1=0
PHASE=1 smoke_run_go_example 60 || rc1=$?
if [ "${rc1}" -eq 0 ]; then
    echo "ERROR: PHASE 1 was expected to crash (non-zero exit) but exited 0"
    exit 1
fi
echo "PHASE 1 exited non-zero as expected (${rc1})"
rm -f "${SMOKE_OUT}" "${SMOKE_BIN}"

# ---- PHASE 2: resume from checkpoint, must complete ----------------------
echo "=== PHASE 2: resume from checkpoint ==="
PHASE=2 smoke_run_go_example 60
grep -q "batch smoke test passed" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in PHASE 2 output" >&2
    exit 1
}
echo "smoke test OK"
