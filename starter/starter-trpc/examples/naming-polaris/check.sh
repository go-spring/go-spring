#!/usr/bin/env bash
#
# Smoke test for the Polaris naming example. Three checks: weighted load
# balancing across two instances, failover when one is killed without
# deregistering (the circuit breaker opens for it), and recovery once it is
# back. Skipped gracefully without docker.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
# This module replaces polaris-go with the SDK fork (see README) and is
# deliberately kept out of go.work, so the workspace must not be used here.
export GOWORK=off
smoke_require_docker -p starter-trpc-naming-polaris -f docker-compose.yml

# The providers and the consumer run as containers, next to Polaris: they are
# built for the architecture of the docker daemon, into a directory the
# daemon can mount — $HOME, since a VM-backed daemon does not see /var/folders.
export BIN_DIR
BIN_DIR="$(mktemp -d "${HOME}/.starter-trpc-polaris-smoke.XXXXXX")"
smoke_cleanup() {
    rm -rf "${BIN_DIR}"
    [ -z "${SMOKE_COMPOSE_DOWN:-}" ] || compose down -v >/dev/null 2>&1 || true
}
arch="$(docker version -f '{{.Server.Arch}}')"
echo "== build linux/${arch} =="
CGO_ENABLED=0 GOOS=linux GOARCH="${arch}" go build -o "${BIN_DIR}/provider" ./provider
CGO_ENABLED=0 GOOS=linux GOARCH="${arch}" go build -o "${BIN_DIR}/consumer" ./consumer

# instances: how many healthy instances Polaris lists for the service. Its
# OpenAPI wants a token; the standalone image ships the polaris/polaris user.
instances() {
    token="$(curl -fsS --max-time 5 -XPOST -H 'Content-Type: application/json' \
        -d '{"name":"polaris","password":"polaris"}' http://127.0.0.1:8090/core/v1/user/login 2>/dev/null |
        python3 -I -c 'import json,sys; print((json.load(sys.stdin).get("loginResponse") or {}).get("token") or "")' 2>/dev/null)"
    curl -fsS --max-time 5 -H "X-Polaris-Token: ${token}" \
        "http://127.0.0.1:8090/naming/v1/instances?namespace=Development&service=trpc.helloworld.polaris.Greeter" 2>/dev/null |
        python3 -I -c 'import json,sys
d = json.load(sys.stdin)
print(sum(1 for i in d.get("instances") or [] if i.get("healthy") is not False))' 2>/dev/null || echo 0
}
wait_instances() {
    echo "== waiting for $1 healthy instance(s) =="
    for _ in $(seq 1 60); do
        if [ "$(instances)" = "$1" ]; then
            return 0
        fi
        sleep 1
    done
    echo "ERROR: $(instances) healthy instance(s), want $1" >&2
    compose logs provider-a provider-b >&2 2>/dev/null || true
    exit 1
}

compose up -d polaris
smoke_wait_tcp 127.0.0.1 8091 90
compose up -d provider-a provider-b
wait_instances 2

echo "== weighted load balancing =="
compose run --rm -e SCENARIO=weights consumer

echo "== killing provider b without deregistering =="
compose kill provider-b
echo "== circuit breaker fails over to a =="
compose run --rm -e SCENARIO=failover consumer

echo "== restarting provider b =="
compose start provider-b
wait_instances 2
echo "== circuit breaker recovers =="
compose run --rm -e SCENARIO=recover consumer

compose down -v >/dev/null 2>&1 || true
echo "== OK =="
