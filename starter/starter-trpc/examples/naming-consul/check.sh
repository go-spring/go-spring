#!/usr/bin/env bash
#
# Smoke test for the Consul naming example: starts Consul, runs two provider
# instances, and checks that the consumer reaches both by name — then stops
# one and checks that only the other answers, which is deregistration.
# Skipped gracefully without docker.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p starter-trpc-naming -f docker-compose.yml

# The providers and the consumer run as containers, next to Consul: they are
# built for the architecture of the docker daemon, into a directory the
# daemon can mount — $HOME, since a VM-backed daemon does not see /var/folders.
export BIN_DIR
BIN_DIR="$(mktemp -d "${HOME}/.starter-trpc-naming-smoke.XXXXXX")"
smoke_cleanup() {
    rm -rf "${BIN_DIR}"
    [ -z "${SMOKE_COMPOSE_DOWN:-}" ] || compose down -v >/dev/null 2>&1 || true
}
arch="$(docker version -f '{{.Server.Arch}}')"
echo "== build linux/${arch} =="
CGO_ENABLED=0 GOOS=linux GOARCH="${arch}" go build -o "${BIN_DIR}/provider" ./provider
CGO_ENABLED=0 GOOS=linux GOARCH="${arch}" go build -o "${BIN_DIR}/consumer" ./consumer

# passing count: how many instances Consul lists as healthy.
passing() {
    curl -fsS "http://127.0.0.1:8500/v1/health/service/trpc.helloworld.naming.Greeter?passing" 2>/dev/null |
        python3 -I -c 'import json,sys; print(len(json.load(sys.stdin)))'
}
wait_passing() {
    echo "== waiting for $1 healthy instance(s) =="
    for _ in $(seq 1 40); do
        [ "$(passing)" = "$1" ] && return 0
        sleep 1
    done
    echo "ERROR: $(passing) healthy instance(s), want $1" >&2
    compose logs provider-a provider-b >&2 2>/dev/null || true
    exit 1
}

compose up -d consul
# The providers register on boot and exit on a refused connection; Consul's
# dev agent takes a moment to come up, so wait for it before starting them.
smoke_wait_healthy starter-trpc-naming-consul 60
compose up -d provider-a provider-b
wait_passing 2

echo "== consumer: both instances answer =="
compose run --rm -e EXPECT_INSTANCES=a,b consumer

echo "== stopping provider b =="
compose stop provider-b
wait_passing 1

echo "== consumer: only a answers =="
compose run --rm -e EXPECT_INSTANCES=a consumer

compose down -v >/dev/null 2>&1 || true
echo "== OK =="
