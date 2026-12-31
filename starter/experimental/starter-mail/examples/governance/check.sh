#!/usr/bin/env bash
#
# Smoke test for starter-mail's governance example. Brings up MailHog via
# docker compose, runs the example and verifies timeout/retry, breaker and
# rate-limit rules take effect and follow live edits of their rule files.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p gs-mail-governance
compose up -d mailhog
smoke_wait_http http://127.0.0.1:8025/ 60
smoke_wait_http http://127.0.0.1:8025/api/v2/messages 30
smoke_run_go_example 60
grep -q "mail governance OK" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
echo "== OK =="
exit 0
