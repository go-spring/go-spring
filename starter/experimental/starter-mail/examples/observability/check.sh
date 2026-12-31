#!/usr/bin/env bash
#
# Smoke test for starter-mail's observability example. Brings up MailHog via
# docker compose, runs the example and asserts health probes, metrics, stdout
# traces and access logs.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d mailhog
smoke_wait_http http://127.0.0.1:8025/ 60
sleep 2
smoke_run_go_example 40
grep -q '"SpanContext"' "${SMOKE_OUT}" || { echo "ERROR: no trace span exported to stdout" >&2; exit 1; }
grep -qE '_app_[a-z0-9_]+_access' "${SMOKE_OUT}" || { echo "ERROR: no access log line in output" >&2; exit 1; }
grep -q "health: actuator probes UP on :9370" "${SMOKE_OUT}" || { echo "ERROR: health probe marker not found" >&2; exit 1; }
echo "== OK =="
exit 0
