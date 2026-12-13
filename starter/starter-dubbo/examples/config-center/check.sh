#!/usr/bin/env bash
#
# Smoke test for dubbo-go's config center: starts ZooKeeper, seeds the node that
# the example's config-center block reads, then runs the example. The example
# calls its own server, and this script asserts both the call and the exported
# service URL — the latter carries group=center-group only if the center's
# provider override reached the server, which is the behavior under test.
# Skipped gracefully without docker.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p starter-dubbo-config-center -f docker-compose.yml

compose up -d zookeeper
# ZooKeeper frequently opens the port well before it can serve znodes, so wait
# for the health check rather than the TCP port alone.
smoke_wait_healthy starter-dubbo-config-center-zk 120

# The node path is the one ZK's config-center implementation builds:
# /dubbo/config/<group>/<data-id>. The payload is one-line JSON, valid YAML,
# so it can be written through zkCli without multi-line quoting.
docker cp conf/center.json starter-dubbo-config-center-zk:/tmp/center.json
compose exec -T zookeeper sh -c '
for p in /dubbo /dubbo/config /dubbo/config/dubbo; do
    zkCli.sh -server 127.0.0.1:2181 create "$p" >/dev/null 2>&1 || true
done
zkCli.sh -server 127.0.0.1:2181 create /dubbo/config/dubbo/dubbo.json "$(cat /tmp/center.json)" >/dev/null
'

smoke_run_go_example 90

# A zero exit only means the process shut down gracefully; the example prints
# the marker after every assertion, so check.sh also proves they all ran.
if ! grep -q "SMOKE OK" "${SMOKE_OUT}"; then
    echo "ERROR: the example exited before reaching its final assertion" >&2
    exit 1
fi

# The center supplied only the service's group. Seeing it in the exported URL
# proves the override was applied to the server that Go-Spring built.
if ! grep 'Export service:' "${SMOKE_OUT}" | grep 'com\.example\.EchoService' | grep -q 'group=center-group'; then
    echo "ERROR: the exported service does not carry group=center-group; the config-center override was not applied" >&2
    exit 1
fi
echo "== config center override applied =="

echo "== OK =="
