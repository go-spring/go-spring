#!/usr/bin/env bash
#
# Smoke test for starter-config-file. Runs the example, which lays down a
# Kubernetes-style ConfigMap mount (with the ..data symlink swap), binds a
# connection pool's gs.Dync[PoolConfig] to the pool.* keys from it, rewrites
# the mount atomically, and asserts a connection expires by age and that the
# refreshed config applies to the next dialed connection. It exits non-zero on
# failure. No external services are required.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 60
echo "== config conformance =="
bash "$(git rev-parse --show-toplevel)/contrib/conformance/config/check.sh" file
echo "== OK =="
exit 0
