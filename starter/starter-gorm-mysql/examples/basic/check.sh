#!/usr/bin/env bash
#
# Smoke test for starter-gorm-mysql. Brings up MySQL via docker compose, runs
# the base profile, then adds Jaeger and runs the "otel" profile. The otel run
# self-asserts the db operation metrics on the actuator; this script then reads
# the spans the run exported to Jaeger and requires GORM query spans carrying
# db.system=mysql — importing starter-otel + starter-gorm-mysql is the entire
# wiring, there is no per-component instrumentation code in the example.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker --profile otel
compose up -d mysql

# Wait for MySQL to report healthy (up to ~90s; first-run init is slow, and the
# port opens before the server can actually serve queries).
smoke_wait_healthy starter-gorm-mysql
smoke_run_go_example 60
compose up -d jaeger
smoke_wait_tcp 127.0.0.1 16686
GS_SPRING_PROFILES_ACTIVE=otel smoke_run_go_example 60
# The run flushed its spans to Jaeger on shutdown. Assert the GORM observe
# plugin's spans arrived with the db semconv attributes (Jaeger stores them as
# span tags); without curl the trace half is skipped with a warning.
if command -v curl >/dev/null 2>&1; then
    traces="$(curl -s 'http://127.0.0.1:16686/api/traces?service=gorm-mysql-example&limit=300' || true)"
    if [ -z "${traces}" ]; then
        echo "ERROR: Jaeger API on :16686 answered nothing" >&2
        exit 1
    fi
    for want in '"key":"db.system","type":"string","value":"mysql"' '"key":"db.operation","type":"string"' '"key":"db.statement","type":"string"'; do
        if ! grep -qF "${want}" <<<"${traces}"; then
            echo "ERROR: Jaeger holds no gorm-mysql-example span tag ${want}" >&2
            exit 1
        fi
    done
    echo "== Jaeger holds GORM query spans (db.system=mysql, db.operation, db.statement) =="
else
    echo "WARNING: curl not found — skipping the Jaeger span assertion"
fi
echo "== OK =="
