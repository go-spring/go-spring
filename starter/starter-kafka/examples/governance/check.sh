#!/usr/bin/env bash
#
# Smoke test for starter-kafka's governance example. Brings up Kafka via docker
# compose and verifies timeout/retry, breaker and rate-limit hot reload.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker
compose up -d kafka

smoke_wait_healthy starter-kafka-governance 120
echo "== creating topic hello =="
for _ in $(seq 1 30); do
    if docker exec starter-kafka-governance kafka-topics.sh --bootstrap-server 127.0.0.1:9092         --create --if-not-exists --topic hello --partitions 1 --replication-factor 1 >/dev/null 2>&1; then
        break
    fi
    sleep 1
done
sleep 5

smoke_run_go_example 60
echo "== OK =="
