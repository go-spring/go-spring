#!/usr/bin/env bash
#
# Smoke test for the starter-migration-goose example. Runs the app, which
# applies the goose SQL migrations to an in-memory sqlite database at startup
# and self-asserts startup apply and idempotency. Exits non-zero on failure.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"

smoke_run_go_example 60
grep -q "startup apply OK" "${SMOKE_OUT}"
grep -q "idempotency OK" "${SMOKE_OUT}"
