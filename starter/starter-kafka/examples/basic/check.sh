#!/usr/bin/env bash
#
# Smoke test for starter-kafka. Brings up Kafka via docker compose and asserts a
# publish/consume round trip.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d kafka

# Wait for Kafka to pass its health check (up to 120s; broker boot is slow).
smoke_wait_healthy starter-kafka 120
# The producer does not retry a produce, so the topic must exist before the
# example publishes; auto-creation races the first publish.
echo "== creating topic hello =="
for _ in $(seq 1 30); do
    if docker exec starter-kafka kafka-topics.sh --bootstrap-server 127.0.0.1:9092         --create --if-not-exists --topic hello --partitions 1 --replication-factor 1 >/dev/null 2>&1; then
        break
    fi
    sleep 1
done
sleep 5

smoke_run_go_example 40
grep -q "publish/consume.*OK" "${SMOKE_OUT}" || { echo "ERROR: expected round-trip marker not found in output" >&2; exit 1; }
echo "== OK =="
