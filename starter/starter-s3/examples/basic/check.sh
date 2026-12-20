#!/usr/bin/env bash
#
# Smoke test for starter-s3. Brings up a local MinIO via docker compose, runs
# the example (which self-asserts an object round trip and exits non-zero on
# failure), then tears the containers down. Skipped gracefully when docker is
# unavailable.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p gs-s3-example
compose up -d

# Wait for the MinIO health endpoint (up to 60s).
echo "== waiting for the service to be ready =="
for _ in $(seq 1 60); do
    if curl -fsS http://127.0.0.1:9000/minio/health/live >/dev/null 2>&1; then
        break
    fi
    sleep 1
done

smoke_run_go_example 60
grep -q "Object round trip OK:" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
echo "== OK =="
exit 0
