#!/usr/bin/env bash
#
# Smoke test for starter-kafka's observability example. Brings up Kafka via
# docker compose and asserts metrics, traces and logs.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d kafka

smoke_wait_healthy starter-kafka-observability 120
echo "== creating topic hello =="
for _ in $(seq 1 30); do
    if docker exec starter-kafka-observability kafka-topics.sh --bootstrap-server 127.0.0.1:9092         --create --if-not-exists --topic hello --partitions 1 --replication-factor 1 >/dev/null 2>&1; then
        break
    fi
    sleep 1
done
sleep 5

smoke_run_go_example 40
grep -q '"SpanContext"' "${SMOKE_OUT}" || { echo "ERROR: no trace span exported to stdout" >&2; exit 1; }
grep -q "health: actuator probes UP" "${SMOKE_OUT}" || { echo "ERROR: expected health marker not found" >&2; exit 1; }
echo "== OK =="
