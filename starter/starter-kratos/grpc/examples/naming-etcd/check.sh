#!/usr/bin/env bash
#
# Smoke test for starter-kratos/grpc etcd naming. Starts etcd, then runs the
# example on the host: the server registers under a key and the self-test
# resolves that key back through the registry to reach it. After shutdown the
# key must be gone (the lease is revoked). Not run in this offline environment.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p starter-kratos-naming -f docker-compose.yml

compose up -d etcd
smoke_wait_tcp 127.0.0.1 2379

smoke_run_go_example 60

if ! grep -q "SMOKE OK" "${SMOKE_OUT}"; then
    echo "ERROR: the example exited before reaching its final assertion" >&2
    exit 1
fi

# Graceful shutdown revokes the registration. Nothing may remain under the key.
if compose exec -T etcd /usr/local/bin/etcdctl get --prefix --keys-only "/microservices/kratos-naming" | grep -q .; then
    echo "ERROR: etcd key /microservices/kratos-naming still registered after shutdown" >&2
    exit 1
fi
echo "== etcd key revoked after shutdown =="
echo "== OK =="
