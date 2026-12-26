#!/usr/bin/env bash
#
# Smoke test for starter-go-zero/zrpc observability. The example switches on
# go-zero's Prometheus and tracing agents in its ServiceRegistrar, makes real
# gRPC calls, scrapes the metrics endpoint and reads the spans back from the
# file batcher, exiting non-zero on failure. Everything is local; no external
# service is needed.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 60
grep -qE '\|\|msg=|\[INFO\]|\[DEBUG\]' "${SMOKE_OUT}" || { echo "ERROR: no log line in output" >&2; exit 1; }
echo "== OK =="
