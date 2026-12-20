#!/usr/bin/env bash
#
# Smoke test for starter-swagger. The starter serves a Swagger UI shell plus a
# generated OpenAPI document over HTTP with no external service, so this just
# runs the example, which self-asserts (fetches the UI + spec) and exits
# non-zero on failure.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 30
echo "== OK =="
exit 0
