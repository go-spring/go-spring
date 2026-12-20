#!/usr/bin/env bash
# Load test for starter-http-client. The binary spins up its own in-process HTTP
# backend, so no docker is needed — just build, run, and let it self-exit after
# the load window. Toggle fault.* in conf/app.properties to inject failures.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 60
echo "== OK =="
exit 0
