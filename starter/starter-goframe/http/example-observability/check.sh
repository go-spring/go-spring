#!/usr/bin/env bash
#
# Smoke test for starter-goframe/http example-observability. Runs the example,
# which scrapes its own /metrics and self-asserts the ghttp request metrics and
# the exported trace span. No external service is needed.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
# This example is not a workspace module: gogf/otelmetric v2.10.2 calls
# runtime.Version(), which the workspace-wide go.opentelemetry.io/contrib
# version 0.68.0 turns into a constant. Building from the example's own go.mod
# (which pins the compatible v0.63.0) keeps the demonstration runnable.
export GOWORK=off
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_run_go_example 30

# The example asserts the same span in-process; this checks the stdout
# exporter's actual output, which is what a developer reading the log sees.
grep -q '"Name": "/hello"' "${SMOKE_OUT}" || {
    echo "ERROR: stdout exporter printed no /hello span" >&2
    exit 1
}
echo "== OK =="
