#!/usr/bin/env bash
#
# Smoke test for the condition router: starts ZooKeeper, seeds the rule and the
# config-center startup key, then runs the example. The example asserts that
# Echo is routed normally while Blocked is routed to an empty set and fails;
# that pair is what proves the rule was applied. Skipped gracefully without
# docker.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p starter-dubbo-router -f docker-compose.yml

compose up -d zookeeper
# ZooKeeper frequently opens the port well before it can serve znodes, so wait
# for the health check rather than the TCP port alone.
smoke_wait_healthy starter-dubbo-router-zk 120

# Two nodes under the config center's path, /dubbo/config/<group>/<key>:
#   - router.json: the startup key the config-center block names; empty so it
#     overrides nothing.
#   - <service key>::.condition-router: the rule the condition router reads.
# Both payloads are one-line JSON (valid YAML), so zkCli can write them.
docker cp conf/router.json starter-dubbo-router-zk:/tmp/router.json
docker cp conf/rule.json starter-dubbo-router-zk:/tmp/rule.json
compose exec -T zookeeper sh -c '
for p in /dubbo /dubbo/config /dubbo/config/dubbo; do
    zkCli.sh -server 127.0.0.1:2181 create "$p" >/dev/null 2>&1 || true
done
zkCli.sh -server 127.0.0.1:2181 create /dubbo/config/dubbo/router.json "$(cat /tmp/router.json)" >/dev/null
zkCli.sh -server 127.0.0.1:2181 create /dubbo/config/dubbo/com.example.EchoService::.condition-router "$(cat /tmp/rule.json)" >/dev/null
'

smoke_run_go_example 120

# A zero exit only means the process shut down gracefully; the example prints
# the marker after every assertion, so check.sh also proves they all ran.
if ! grep -q "SMOKE OK" "${SMOKE_OUT}"; then
    echo "ERROR: the example exited before reaching its final assertion" >&2
    exit 1
fi

if ! grep -q "Blocked filtered:" "${SMOKE_OUT}"; then
    echo "ERROR: the example did not report the routed failure" >&2
    exit 1
fi

echo "== OK =="
