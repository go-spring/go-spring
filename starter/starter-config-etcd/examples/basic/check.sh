#!/usr/bin/env bash
#
# Smoke test for starter-config-etcd. Brings up a standalone etcd via docker
# compose, runs the example (which self-asserts and exits non-zero on
# failure), then tears the container down. Skipped gracefully when docker is
# unavailable.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d

# Wait for the etcd health endpoint (a raw TCP probe both fails in some shells
# and accepts before etcd can serve). etcd boot is fast, allow up to 60s.
smoke_wait_http http://127.0.0.1:2379/health 60

smoke_run_go_example 60
echo "== config conformance =="
bash "$(git rev-parse --show-toplevel)/contrib/conformance/config/check.sh" etcd
echo "== OK =="
exit 0
