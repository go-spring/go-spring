#!/usr/bin/env bash
#
# Smoke test for starter-governance-consul. Brings up a dev-mode Consul via
# docker compose, runs the example (which self-asserts and exits non-zero on
# failure), then tears the container down. Skipped gracefully without docker.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d

smoke_wait_http http://127.0.0.1:8500/v1/status/leader 60

smoke_run_go_example 60
echo "== OK =="
exit 0
