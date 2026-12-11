#!/usr/bin/env bash
#
# Smoke test for the ZooKeeper naming example: starts ZooKeeper, runs the
# example — which registers one Triple provider in ZooKeeper and discovers it
# back by interface and group — and exits non-zero when the discovered call
# fails. The compose project is torn down by the smoke library on exit.
# Skipped gracefully without docker.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p starter-dubbo-naming -f docker-compose.yml

compose up -d zookeeper
# ZooKeeper frequently opens the port well before it can serve znodes, so wait
# for the health check rather than the TCP port alone.
smoke_wait_healthy starter-dubbo-naming-zk 120

smoke_run_go_example 90

# A zero exit only means the process shut down gracefully; the example prints
# the marker after every assertion, so check.sh also proves they all ran.
if ! grep -q "SMOKE OK" "${SMOKE_OUT}"; then
    echo "ERROR: the example exited before reaching its final assertion" >&2
    exit 1
fi

echo "== OK =="
