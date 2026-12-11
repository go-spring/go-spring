#!/usr/bin/env bash
#
# Smoke test for starter-kitex example-tls. Runs the example, which
# self-asserts a TLS round trip and a plaintext client's rejection, and exits
# non-zero on failure. No external service is needed.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 40
echo "== OK =="
