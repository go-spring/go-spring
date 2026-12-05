#!/usr/bin/env bash
#
# Smoke test for starter-outbox-gorm. The database is in-memory sqlite and the
# binder is an in-process "mem" implementation, so this just runs the example,
# which publishes committed / rolled-back / flaky / poison records, waits for
# the relay to settle, self-asserts delivery, retry and dead-letter behavior,
# and exits non-zero on failure.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"

CGO_ENABLED=1 smoke_run_go_example 30
echo "outbox example smoke test passed"
