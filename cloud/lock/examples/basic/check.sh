#!/usr/bin/env bash
#
# Smoke test for the lock example. It runs the starter-shaped demo app — the
# locker arrives via "spring.lock.demo" + backend=memory configuration, business code
# injects lock.Locker — and asserts every demo step completed: the critical
# section, the contended skip, and the election handover. The backend is the
# in-process MemoryLocker via starter-lock-memory; no external services.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"

smoke_run_go_example 60
grep -q "demo: finished critical section" "${SMOKE_OUT}"
grep -q "demo: contended TryAcquire correctly skipped" "${SMOKE_OUT}"
grep -q "demo: leadership handed over" "${SMOKE_OUT}"
