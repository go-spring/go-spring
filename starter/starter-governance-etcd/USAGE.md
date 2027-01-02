# starter-governance-etcd Usage — Reference

[English](USAGE.md) | [中文](USAGE_CN.md)

Detailed usage reference. Overview: [README.md](README.md). Every behavior
claim below is verified against the starter source (`starter.go`,
`governance_test.go`), the shared transport
[`cloud/governance/capability/source`](../../cloud/governance/capability/source),
and the runnable, self-asserting [examples/basic/](examples/basic/).

**Activation**: any `spring.governance.source` property arms the conditional
module (`gs.OnProperty` is a **prefix** check). The `backend` entry then
arbitrates which imported source starter owns the block; when it is `etcd`,
one `source.Source[T]` bean is registered per root listed in the
`spring.governance.source.key` table. A blank import with no such property
registers nothing.

---

## 1. Complete worked project

A service whose endpoint-selection rules live in their OWN etcd key and
hot-reload live.

**conf/app.properties** — the whole bootstrap surface:

```properties
spring.governance.source.backend=etcd
spring.governance.source.endpoints=127.0.0.1:2379
spring.governance.source.app-name=demo
```

The transport block is shared by every root. Each root's document key defaults
to `/<app-name>/governance/<root>.yaml`; an explicit `key.<root>` entry
overrides it. A root whose derived key has no document stays unconfigured; an
explicitly configured key that is missing fails startup.

**The selection document** (seed `/demo/governance/loadbalance.yaml` before
startup):

```yaml
balancer: round_robin
request-failures: 5
services:
  - service: demo:service
    balancer: least_conn
```

**Observe the selection** through the runtime the client starters inject:

```go
type demo struct {
    Center *outbound.Runtime `autowire:""`
}

// One chain per service; the chain reads the current selection on every Pick.
chain, err := d.Center.LoadBalance.Chain(
    func(context.Context) ([]discovery.Endpoint, error) {
        return []discovery.Endpoint{{Addr: "10.0.0.1:8080", Healthy: true, Weight: 1}}, nil
    }, "demo:service")
fmt.Println(chain.Selection().Balancer) // round_robin, then least_conn after the push
```

**Verify** (with a local etcd, e.g. `examples/basic/docker-compose.yml`):

```bash
docker compose up -d
etcdctl put /demo/governance/loadbalance.yaml "$(cat loadbalance.yaml)"   # seed BEFORE the app starts
go run .
etcdctl put /demo/governance/loadbalance.yaml 'balancer: least_conn'
# no restart: the next Pick resolves least_conn
```

The runnable [examples/basic/](examples/basic/) is exactly this shape: it seeds `round_robin`,
publishes `least_conn` after one second, polls the chain's selection, and
self-terminates once the flip is observed. `examples/basic/check.sh` wraps it in docker
compose.

---

## 2. Assembly & timing

### 2.1 The Source contract

`source.Source` is two methods; both carry the document's version and origin:

```go
type Snapshot[T any] struct {
    Value   T      // the document
    Version string // source-defined, opaque: etcd's ModRevision here
    Source  string // "etcd:<key>"
}

type Source[T any] interface {
    Snapshot() Snapshot[T]
    Subscribe(cb func(ctx context.Context, snapshot Snapshot[T]))
}
```

Deliveries are serialized and forward-only. The center trusts both guarantees.

### 2.2 Lifecycle

```
import starter-governance-etcd
  └─ gs.Module(gs.OnProperty("spring.governance.source"))
        ├─ bind ${spring.governance.source.backend}; another value ⇒ step aside
        ├─ bind ${spring.governance.source} (endpoints are expr-required)
        ├─ Provide etcdHub                ← one shared client for every root
        │      .Destroy(etcdHub.Close)
        └─ BindEach ${spring.governance.source.key}: root → key
             └─ Provide EtcdSource[T] per root
                  .Init((*EtcdSource[T]).Init)     ← opens that root's watch
                  .Destroy((*EtcdSource[T]).Close) ← cancels the watch only
  ├─ etcdHub: clientv3.New(...) shared by the sources
  ├─ each EtcdSource: initial Get (5s) seeds its snapshot
  ├─ each root's center wired: adopts Snapshot() during construction
  └─ on SIGTERM: sources destroyed first (watches canceled), then the hub (client closed)
```

### 2.3 One publish, end to end

1. `etcdctl put <key> <document>` writes a new value; etcd assigns it a new
   `ModRevision`.
2. The watch stream delivers the PUT. A byte-identical value is ignored.
3. `source.Parse` binds the document to `loadbalance.Settings`. A parse failure
   logs under `_app_governance_etcd`, keeps the last good snapshot, and pushes
   nothing.
4. On success the snapshot is pushed as
   `Snapshot{Value, Version: "<ModRevision>", Source: "etcd:<key>"}`.
5. The center skips a version already applied, otherwise applies the new
   selection and records `applied/seen/state` for `/governance`.

A **DELETE** is not a PUT and is ignored: the last good document keeps serving.
To configure nothing, publish a document with no keys (or `balancer: ""`).

---

## 3. Configuration Keys

The transport block lives under `spring.governance.source` (exact match):

| Key | Default | Behavior | Misconfiguration |
|-----|---------|----------|------------------|
| `backend` | — (**required**) | must be `etcd`; any other value makes this starter step aside | missing → bind fails at startup |
| `endpoints` | — (**required**) | one address or a comma-separated cluster list | empty → bind fails at startup |
| `app-name` | `""` | application identity used to derive a root's default key | required when a root has no explicit entry |
| `username` / `password` | `""` | etcd auth; empty means anonymous | wrong credentials → initial `Get` fails → startup error |
| `dial-timeout` | `5s` | initial dial bound | too low → flaky startup on a slow cluster |
| `tls.*` | off | shared starter-etcd TLS block | wrong CA/cert → dial or `Get` fails |
| `format` | key extension, else `properties` | `yaml` / `json` / `properties` / `toml`; shared by all roots | wrong-but-known format → parse error |

The locator table lives under `spring.governance.source.key` (exact match):

| Key | Default | Behavior | Misconfiguration |
|-----|---------|----------|------------------|
| `loadbalance` / `timeoutretry` / `ratelimit` / `circuitbreaker` / `admission` / `fault` | `/<app-name>/governance/<root>.yaml` | etcd key holding that root's document; an entry overrides the derived key | unknown root name → wiring error; empty value → wiring error; no entries and no `app-name` → wiring error |

### Document shape

The document is `loadbalance.Settings`:

```yaml
balancer: round_robin          # default selection for every service
request-failures: 5            # outlier-suspension thresholds
zone-aware: true
services:                      # per-service overrides, first match wins
  - service: redis:cache       # exact label a client registered
    balancer: consistent_hash
    consistent-hash-replicas: 200
    match:                     # optional metadata selector
      version:
        prefix: v2.
```

There is no `spring.governance.*` wrapper and no "must carry a key" rule: the
address in the `key` table already identifies the root, so the document's
content is that root's own config — keys it omits keep their zero value, and a
document that binds nothing configures nothing. Each root has its own document
type (`loadbalance.Settings`, `resilience.TimeoutRetrySettings`,
`resilience.RateLimitSettings`, `resilience.BreakerSettings`,
`admission.Settings`, `fault.Document`) at its own key.

`consistent_hash` and `zone-aware` read their routing input from the caller, not
from the document: the application binds `chain.WithOptions(ctx,
chain.Options{HashKey: k})` for affinity or `chain.Options{Zone: z}` for locality
before the call, and the load-balancing executor reads it on each round. A
starter never derives a key on the caller's behalf. Without a bound key
`consistent_hash` falls back to round-robin, and without a zone `zone-aware`
passes through to the underlying strategy.

---

## 4. Verification & fault drills

### 4.1 Cold seed

```bash
etcdctl put /demo/governance/loadbalance.yaml "$(cat governance.yaml)"
go run .        # boots; the initial Get seeds the snapshot
```

### 4.2 Watch push (hot reload)

```bash
go run . &
etcdctl put /demo/governance/loadbalance.yaml 'balancer: least_conn'
```

No restart; the chain's next `Selection().Balancer` is `least_conn`.

### 4.3 Bad value keeps the last good snapshot

```bash
etcdctl put /demo/governance/loadbalance.yaml 'balancer: no_such_strategy'
```

Expected: the root logs a `loadbalance: config apply failed` Error under
`log.TagAppDef` (not the `_app_governance_etcd` tag); the selection stays on the
last good document; nothing is pushed. `/governance` reports
`state: failed`, `seen` = the bad version's ModRevision, `applied` = the last good
one.

### 4.4 Missing key / bad seed fails startup

| Drill | Expected |
|-------|----------|
| explicitly configured key absent before boot | `governance etcd source: key <key> is empty` |
| derived (app-name) key absent before boot | no error; that root stays unconfigured |
| unparseable document | `source.Parse` error during construction |
| etcd unreachable | `governance etcd source: get <key> failed` |

### 4.5 Deleting the key

`etcdctl del <key>` fires a DELETE the source ignores. The last good document
keeps serving. Publish an empty document to configure nothing.

### 4.6 Smoke test

```bash
cd examples/basic/ && ./check.sh    # docker-gated: compose up etcd, run the self-asserting examples/basic/
```

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Selection never changes | (a) byte-identical or equal document; (b) unparseable document; (c) another source already bound the root's single source slot | Check `_app_governance_etcd`; configure exactly one source |
| `/governance` shows `state: failed`, `seen != applied` | the last pushed version was rejected; the previous one still serves | Read `error`; fix the document and re-push |
| Startup fails `key <key> is empty` | key not seeded before boot | seed the key first |
| Startup fails `get <key> failed` | unreachable cluster or auth required without credentials | check `endpoints` / `username` / `password` |
| Parse error on a key with no extension | format inference defaulted to `properties` | set `spring.governance.source.format` |

---

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 1 transport block (`backend`, endpoints, auth, timeout, TLS, format) + 1 locator table (`key.<root>`) |
| Required | `backend`, `endpoints`, plus `app-name` or at least one `key.<root>` entry |
| Quickstart external deps | 1 (etcd; compose file provided) |
| "Watch out" entries | 2 (one watch per configured root, no watch-gap surfacing) |

Design suspects:

- **No watch-gap surfacing.** A dropped/compacted watch or a rejected auth
  refresh produces no log or metric; DELETEs are silently ignored.
- **One source per root, one transport for all.** The adapter shares one etcd
  client and opens one watch per configured root, matching the "one root, one
  key" rule of the transport package. The number of watches equals the number of
  roots named in the `key` table.
