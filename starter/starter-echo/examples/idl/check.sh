#!/usr/bin/env bash
#
# Smoke test for starter-echo. Runs the example, which self-asserts its
# behavior and exits non-zero on failure. After the graceful exit it verifies
# that every port was released, so no server outlives the process. No external
# service is needed.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
# The committed greet/ and openapi.json are what check.sh runs, so prove they
# are what the IDL generates today: regenerate and compare. On drift the
# freshly generated files are left in place, which is the fix to commit.
before="$(mktemp -d)"
cp -R idl/greet idl/openapi.json "${before}/"
./idl/gen.sh >/dev/null
if ! diff -r "${before}/greet" idl/greet >/dev/null || ! cmp -s "${before}/openapi.json" idl/openapi.json; then
    echo "ERROR: idl/greet or idl/openapi.json is stale: run idl/gen.sh and commit the result" >&2
    diff -rq "${before}/greet" idl/greet >&2 || true
    rm -rf "${before}"
    exit 1
fi
rm -rf "${before}"
echo "== generated code matches idl/greet.idl =="

smoke_run_go_example 40

# A zero exit only means the process shut down gracefully; the example prints
# the marker after every assertion, so check.sh also proves they all ran.
if ! grep -q "SMOKE OK" "${SMOKE_OUT}"; then
    echo "ERROR: the example exited before reaching its final assertion" >&2
    exit 1
fi

# smoke.Main turns the SIGTERM the example sends itself into a graceful shutdown
# and a zero exit; the process is gone by now, so the listening ports may no
# longer accept connections.
for port in 8044; do
    if (exec 3<>"/dev/tcp/127.0.0.1/${port}") 2>/dev/null; then
        exec 3>&- 3<&- 2>/dev/null || true
        echo "ERROR: port ${port} still accepts connections after shutdown" >&2
        exit 1
    fi
    echo "== port ${port} released =="
done
echo "== OK =="
