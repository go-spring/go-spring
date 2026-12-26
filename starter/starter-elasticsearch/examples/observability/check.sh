#!/usr/bin/env bash
#
# Smoke test for starter-elasticsearch's observability example. Brings up
# Elasticsearch via docker compose, runs the example and asserts metrics,
# traces and access logs.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d elasticsearch

# Wait for Elasticsearch to answer on its HTTP port (up to 120s; ES is slow to boot).
smoke_wait_http http://127.0.0.1:9200 120

smoke_run_go_example 60
grep -q '"SpanContext"' "${SMOKE_OUT}" || { echo "ERROR: no trace span exported to stdout" >&2; exit 1; }
grep -qF '"Key":"db.system","Value":{"Type":"STRING","Value":"elasticsearch"}' "${SMOKE_OUT}" || {
    echo "ERROR: expected an Elasticsearch span with db.system=elasticsearch in trace output" >&2
    exit 1
}
grep -q "observability OK:" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
echo "== OK =="
exit 0
