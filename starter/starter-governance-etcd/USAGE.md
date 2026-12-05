# starter-governance-etcd Usage — Reference

[English](USAGE.md) | [中文](USAGE_CN.md)

Detailed usage reference. Overview: [README.md](README.md). Every behavior
claim below is verified against the starter source (`starter.go`,
`governance_test.go`), the shared transport
[`cloud/governance/capability/source`](../../cloud/governance/capability/source),
and the runnable, self-asserting [example](example).

**Activation**: any `source.etcd.*` property arms the conditional module
(`gs.OnProperty` is a **prefix** check), and one
`source.Source[loadbalance.Settings]` bean is registered. A blank import with no
such property registers nothing.

---

## 1. Complete worked project

A service whose endpoint-selection rules live in their OWN etcd key and
hot-reload live.

**conf/app.properties** — the whole bootstrap surface:

```properties
source.etcd.endpoints=127.0.0.1:2379
source.etcd.key=/app/governance.yaml
```

**The selection document** (seed it before startup):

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
    Center *governance.Runtime `autowire:""`
}

// One chain per service; the chain reads the current selection on every Pick.
chain, err := d.Center.LoadBalance.Chain(ctx,
    func(context.Context) ([]discovery.Endpoint, error) {
        return []discovery.Endpoint{{Addr: "10.0.0.1:8080", Healthy: true, Weight: 1}}, nil
    }, "demo:service")
fmt.Println(chain.Selection().Balancer) // round_robin, then least_conn after the push
```

**Verify** (with a local etcd, e.g. `example/docker-compose.yml`):

```bash
docker compose up -d
etcdctl put /app/governance.yaml "$(cat governance.yaml)"   # seed BEFORE the app starts
go run .
etcdctl put /app/governance.yaml 'balancer: least_conn'
# no restart: the next Pick resolves least_conn
```

The runnable [example](example) is exactly this shape: it seeds `round_robin`,
publishes `least_conn` after one second, polls the chain's selection, and
self-terminates once the flip is observed. `example/check.sh` wraps it in docker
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
  └─ gs.Module(gs.OnProperty("source.etcd"))
        ├─ bind ${source.etcd.*} (endpoints and key are expr-required)
        └─ Provide EtcdSource
             .Init((*EtcdSource).Init)        ← opens the watch stream
             .Destroy((*EtcdSource).Close)    ← cancels watch + closes client
  ├─ NewEtcdSource: clientv3.New(...), initial Get (5s) seeds the snapshot
  ├─ selection center wired: adopts Snapshot() during construction
  └─ on SIGTERM: center Destroy → EtcdSource.Close()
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

All keys live under `source.etcd` (exact match):

| Key | Default | Behavior | Misconfiguration |
|-----|---------|----------|------------------|
| `endpoints` | — (**required**) | one address or a comma-separated cluster list | empty → bind fails at startup |
| `key` | — (**required**) | the KV key holding the document; also the format-inference source | empty → bind fails at startup |
| `username` / `password` | `""` | etcd auth; empty means anonymous | wrong credentials → initial `Get` fails → startup error |
| `dial-timeout` | `5s` | initial dial bound | too low → flaky startup on a slow cluster |
| `tls.*` | off | shared starter-etcd TLS block | wrong CA/cert → dial or `Get` fails |
| `format` | key extension, else `properties` | `yaml` / `json` / `properties` / `toml` | wrong-but-known format → parse error |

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

There is no `spring.governance.*` wrapper and no "must carry a key" rule: keys
the document omits keep their zero value, and a document that binds nothing
configures nothing.

---

## 4. Verification & fault drills

### 4.1 Cold seed

```bash
etcdctl put /app/governance.yaml "$(cat governance.yaml)"
go run .        # boots; the initial Get seeds the snapshot
```

### 4.2 Watch push (hot reload)

```bash
go run . &
etcdctl put /app/governance.yaml 'balancer: least_conn'
```

No restart; the chain's next `Selection().Balancer` is `least_conn`.

### 4.3 Bad value keeps the last good snapshot

```bash
etcdctl put /app/governance.yaml 'balancer: no_such_strategy'
```

Expected: an Error log under `_app_governance_etcd`; the selection stays on the
last good document; nothing is pushed. `/governance` reports
`state: failed`, `seen` = the bad version's ModRevision, `applied` = the last good
one.

### 4.4 Missing key / bad seed fails startup

| Drill | Expected |
|-------|----------|
| key absent before boot | `governance etcd source: key <key> is empty` |
| unparseable document | `source.Parse` error during construction |
| etcd unreachable | `governance etcd source: get <key> failed` |

### 4.5 Deleting the key

`etcdctl del <key>` fires a DELETE the source ignores. The last good document
keeps serving. Publish an empty document to configure nothing.

### 4.6 Smoke test

```bash
cd example && ./check.sh    # docker-gated: compose up etcd, run the self-asserting example
```

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Selection never changes | (a) byte-identical or equal document; (b) unparseable document; (c) another source already bound the root's single source slot | Check `_app_governance_etcd`; configure exactly one source |
| `/governance` shows `state: failed`, `seen != applied` | the last pushed version was rejected; the previous one still serves | Read `error`; fix the document and re-push |
| Startup fails `key <key> is empty` | key not seeded before boot | seed the key first |
| Startup fails `get <key> failed` | unreachable cluster or auth required without credentials | check `endpoints` / `username` / `password` |
| Parse error on a key with no extension | format inference defaulted to `properties` | set `source.etcd.format` |

---

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 6 groups (`endpoints`, `key`, auth, timeout, TLS, format) |
| Required | 2 (`endpoints`, `key`) |
| Quickstart external deps | 1 (etcd; compose file provided) |
| "Watch out" entries | 2 (single logical key, no watch-gap surfacing) |

Design suspects:

- **No watch-gap surfacing.** A dropped/compacted watch or a rejected auth
  refresh produces no log or metric; DELETEs are silently ignored.
- **One root per source.** This adapter feeds the selection root. A deployment
  that wants etcd to drive several roots needs one source per root (one key
  each), matching the "one root, one key" rule of the transport package.
