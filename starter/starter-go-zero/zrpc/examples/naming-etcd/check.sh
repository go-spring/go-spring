#!/usr/bin/env bash
#
# Smoke test for starter-go-zero/zrpc etcd naming. Starts etcd, then runs the
# example on the host: one zrpc server registers under a key and the client
# resolves that key to reach it. After the process shuts down, the key must be
# gone (the lease is revoked). The example exits non-zero on failure.
#
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"
source "$(git rev-parse --show-toplevel)/scripts/smoke/lib.sh"
smoke_require_docker -p starter-go-zero-naming -f docker-compose.yml

compose up -d etcd
smoke_wait_healthy starter-go-zero-naming-etcd 60

smoke_run_go_example 60

# The app already exits non-zero if the server is not reachable; this pins the
# success marker in its output as well.
grep -q "PASS: server reached via etcd key" "${SMOKE_OUT}"

# Graceful shutdown revokes the registration. Nothing may remain under the key.
if docker compose exec -T etcd /usr/local/bin/etcdctl get --prefix --keys-only greet-rpc | grep -q .; then
    echo "ERROR: etcd key greet-rpc still registered after shutdown" >&2
    exit 1
fi
echo "== etcd key revoked after shutdown =="
echo "== OK =="
