#!/usr/bin/env bash
#
# Smoke test for the tracing example: starts Jaeger, runs the example — which
# makes two traced calls and reads its own trace back from Jaeger — and checks
# it found what it expected. Skipped gracefully without docker.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p starter-trpc-tracing -f docker-compose.yml

compose up -d
smoke_wait_tcp 127.0.0.1 16686 60

# The example is built and run as a binary rather than through "go run": it
# exits by sending itself SIGTERM, which "go run" intermittently reports as a
# failure on a passing run.
echo "== example boot =="
out="$(mktemp)"
bin="$(mktemp)"
rm -f "${bin}"
SMOKE_OUT="${out}"
go build -o "${bin}" . >"${out}" 2>&1 || { cat "${out}"; exit 1; }
"${bin}" >>"${out}" 2>&1 &
pid=$!
( sleep 40; kill -9 "${pid}" 2>/dev/null ) &
watchdog=$!
rc=0
wait "${pid}" 2>/dev/null || rc=$?
kill "${watchdog}" 2>/dev/null || true
wait "${watchdog}" 2>/dev/null || true
rm -f "${bin}"
cat "${out}"
if ! grep -q "^jaeger: a trace holds" "${out}"; then
    echo "FAIL: the example did not find its trace in Jaeger" >&2
    exit 1
fi
if [ "${rc}" -ne 0 ]; then
    echo "== FAILED ==" >&2
    exit "${rc}"
fi
compose down -v >/dev/null 2>&1 || true
echo "== OK =="
