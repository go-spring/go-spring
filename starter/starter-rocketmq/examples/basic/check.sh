#!/usr/bin/env bash
#
# Smoke test for starter-rocketmq. Brings up RocketMQ via docker compose,
# runs the base profile, then adds Jaeger and runs the "otel" profile.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p gs-rocketmq-example --profile otel
compose up -d namesrv broker

smoke_wait_tcp 127.0.0.1 9876 90
smoke_wait_tcp 127.0.0.1 10911 90

topic_created=false
for _ in $(seq 1 60); do
    if docker exec rmqbroker sh mqadmin updateTopic -n namesrv:9876 -c DefaultCluster -t hello 2>/dev/null | grep -q success; then
        topic_created=true
        break
    fi
    sleep 2
done
if [ "${topic_created}" != true ]; then
    echo "ERROR: could not create topic hello in 120s"
    exit 1
fi

topics_ready=false
for _ in $(seq 1 30); do
    if docker exec rmqbroker sh mqadmin topicList -n namesrv:9876 2>/dev/null | grep -qw hello; then
        topics_ready=true
        break
    fi
    sleep 2
done
if [ "${topics_ready}" != true ]; then
    echo "ERROR: topic hello not visible on the name server in 60s"
    exit 1
fi

smoke_run_go_example 90
grep -q "health: actuator probes UP on :9370" "${SMOKE_OUT}" || {
    echo "ERROR: expected success marker not found in output" >&2
    exit 1
}
compose up -d jaeger
smoke_wait_tcp 127.0.0.1 16686
GS_SPRING_PROFILES_ACTIVE=otel smoke_run_go_example 90
echo "== OK =="
