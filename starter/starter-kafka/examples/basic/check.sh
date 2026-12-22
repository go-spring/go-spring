#!/usr/bin/env bash
#
# Smoke test for starter-kafka. Brings up Kafka via docker compose, runs the
# base profile, then adds Jaeger and runs the "otel" profile.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker --profile otel
compose up -d kafka

# Wait for Kafka to accept connections (up to 60s; broker boot is slow).
smoke_wait_tcp 127.0.0.1 9092 60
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
compose up -d jaeger
smoke_wait_tcp 127.0.0.1 16686
GS_SPRING_PROFILES_ACTIVE=otel smoke_run_go_example 40
echo "== OK =="
