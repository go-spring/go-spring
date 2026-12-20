#!/usr/bin/env bash
#
# Smoke test for starter-config-file (configtree). Runs the example, which lays
# down a Kubernetes-style Secret mount (flat scalar key files with the ..data
# symlink swap), binds gs.Dync fields to values from it, rewrites the mount
# atomically, and asserts the bound fields hot-reload. It exits non-zero on
# failure. No external services are required.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 60
echo "== OK =="
exit 0
