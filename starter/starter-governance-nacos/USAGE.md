# starter-governance-nacos Usage — Reference

[English](USAGE.md) | [中文](USAGE_CN.md)

Detailed usage reference. Overview: [README.md](README.md). Every behavior
claim below is verified against the starter source (`starter.go`,
`governance_test.go`), the shared transport
[`cloud/governance/capability/source`](../../cloud/governance/capability/source),
and the runnable, self-asserting [examples/basic/](examples/basic/).

**Nacos 3.2+** — the v1 HTTP API is gone; this starter reads/listens through
the SDK's gRPC path and works on 2.x/3.x. The `curl` commands in this document
target Nacos 2.x; use the console or the SDK on 3.x.

**Activation**: any `spring.governance.source` property arms the conditional
module (`gs.OnProperty` is a **prefix** check). The `backend` entry then
arbitrates which imported source starter owns the block; when it is `nacos`,
one `source.Source[T]` bean is registered per root listed in the
`spring.governance.source.data-id` table. A blank import with no such property
registers nothing.

---

## 1. Complete worked project

A service whose endpoint-selection rules live in their OWN Nacos dataId and
hot-reload live.

**conf/app.properties** — the whole bootstrap surface:

```properties
spring.governance.source.backend=nacos
spring.governance.source.server=127.0.0.1:8848
spring.governance.source.app-name=demo
```

The transport block is shared by every root. Each root's document dataId
defaults to `<app-name>-governance-<root>.yaml`; an explicit `data-id.<root>`
entry overrides it. A root whose derived dataId has no document stays
unconfigured; an explicitly configured dataId that is missing fails startup.

**The selection document** (publish it before startup):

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

**Verify** (with a local Nacos, e.g. `examples/basic/docker-compose.yml`):

```bash
docker compose up -d
# publish the seed document through the Nacos HTTP open API
curl -X POST 'http://127.0.0.1:8848/nacos/v1/cs/configs' \
  -d 'dataId=demo-governance-loadbalance.yaml' -d 'group=DEFAULT_GROUP' \
  --data-urlencode 'content=balancer: round_robin'
go run .
curl -X POST 'http://127.0.0.1:8848/nacos/v1/cs/configs' \
  -d 'dataId=demo-governance-loadbalance.yaml' -d 'group=DEFAULT_GROUP' \
  --data-urlencode 'content=balancer: least_conn'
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
    Version string // source-defined, opaque: a content hash here
    Source  string // "nacos:<group>/<dataId>"
}

type Source[T any] interface {
    Snapshot() Snapshot[T]
    Subscribe(cb func(ctx context.Context, snapshot Snapshot[T]))
}
```

Deliveries are serialized and forward-only. The center trusts both guarantees.
Nacos exposes no revision on its change callback, so the version is a short
content hash; a re-push of identical content is deduped and pushes nothing.

### 2.2 Lifecycle

```
import starter-governance-nacos
  └─ gs.Module(gs.OnProperty("spring.governance.source"))
        ├─ bind ${spring.governance.source.backend}; another value ⇒ step aside
        ├─ bind ${spring.governance.source} (server is expr-required)
        ├─ Provide nacosHub               ← one shared client for every root
        │      .Destroy(nacosHub.Close)
        └─ BindEach ${spring.governance.source.data-id}: root → dataId
             └─ Provide NacosSource[T] per root
                  .Init((*NacosSource[T]).Init)     ← installs that root's listener
                  .Destroy((*NacosSource[T]).Close) ← removes the listener only
  ├─ nacosHub: NewConfigClient(...) shared by the sources
  ├─ each NacosSource: GetConfig seeds its snapshot
  ├─ each root's center wired: adopts Snapshot() during construction
  └─ on SIGTERM: sources destroyed first (listeners removed), then the hub (client closed)
```

### 2.3 One publish, end to end

1. A config publish changes the dataId's content; Nacos invokes the listener
   with the new content.
2. A byte-identical value is ignored (Nacos may re-push on reconnect).
3. `source.Parse` binds the document to `loadbalance.Settings`. A parse failure
   logs under `_app_governance_nacos`, keeps the last good snapshot, and pushes
   nothing.
4. On success the snapshot is pushed as
   `Snapshot{Value, Version: <content hash>, Source: "nacos:<group>/<dataId>"}`.
5. The center skips a version already applied, otherwise applies the new
   selection and records `applied/seen/state` for `/governance`.

A delete of the dataId is not a publish the listener reports; the last good
document keeps serving. To configure nothing, publish a document with no keys
(or `balancer: ""`).
⚠ Unlike the other three backends (consul/etcd/k8s keep the previous version),
publishing **empty content** on Nacos parses to the zero value and is pushed —
it really clears that root's rules; do not use an empty document as "pause updates".

---

## 3. Configuration Keys

The transport block lives under `spring.governance.source` (exact match):

| Key | Default | Behavior | Misconfiguration |
|-----|---------|----------|------------------|
| `backend` | — (**required**) | must be `nacos`; any other value makes this starter step aside | missing → bind fails at startup |
| `server` | — (**required**) | one address or a comma-separated cluster list | empty → bind fails at startup |
| `app-name` | `""` | application identity used to derive a root's default dataId | required when a root has no explicit entry |
| `group` | `DEFAULT_GROUP` | group locating every document | wrong group → the seed `GetConfig` fails |
| `namespace` | `""` | namespace id; empty uses `public` | wrong namespace → seed fails |
| `username` / `password` | `""` | Nacos auth; empty means anonymous | wrong credentials → seed/listener fails |
| `timeout` | `5s` | per Nacos API call | too low → flaky startup on a slow server |
| `scheme` / `context-path` / `grpc-port` | SDK defaults | server-level options behind gateways | wrong values → dial failures |
| `format` | dataId extension, else `properties` | `yaml` / `json` / `properties` / `toml`; shared by all roots | wrong-but-known format → parse error |

The locator table lives under `spring.governance.source.data-id` (exact match):

| Key | Default | Behavior | Misconfiguration |
|-----|---------|----------|------------------|
| `loadbalance` / `timeoutretry` / `ratelimit` / `circuitbreaker` / `admission` / `fault` | `<app-name>-governance-<root>.yaml` | dataId holding that root's document; an entry overrides the derived dataId | unknown root name → wiring error; empty value → wiring error; no entries and no `app-name` → wiring error |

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
dataId in the `data-id` table already identifies the root, so the document's
content is that root's own config — keys it omits keep their zero value, and a
document that binds nothing configures nothing. Each root has its own document
type (`loadbalance.Settings`, `resilience.TimeoutRetrySettings`,
`resilience.RateLimitSettings`, `resilience.BreakerSettings`,
`admission.Settings`, `fault.Document`) at its own dataId.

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
curl -X POST 'http://127.0.0.1:8848/nacos/v1/cs/configs' \
  -d 'dataId=demo-governance-loadbalance.yaml' -d 'group=DEFAULT_GROUP' \
  --data-urlencode 'content=balancer: round_robin'
go run .        # boots; the initial GetConfig seeds the snapshot
```

### 4.2 Publish push (hot reload)

```bash
# with the app running, publish a new document (same curl shape) with least_conn
```

No restart; the chain's next `Selection().Balancer` is `least_conn`.

### 4.3 Bad value keeps the last good snapshot

Publish `balancer: no_such_strategy`. Expected: the root logs a
`loadbalance: config apply failed` Error under `log.TagAppDef` (not the
`_app_governance_nacos` tag); the selection stays on the last good document; nothing
is pushed. `/governance` reports `state: failed`, `seen` = the bad content hash,
`applied` = the last good hash.

### 4.4 Missing dataId / bad seed fails startup

| Drill | Expected |
|-------|----------|
| explicitly configured dataId absent before boot | seed `GetConfig` fails → startup error |
| derived (app-name) dataId absent before boot | no error; the root stays unconfigured |
| unparseable document | `source.Parse` error during construction |
| Nacos unreachable | `governance nacos source: get <group>/<dataId> failed` |

### 4.5 Smoke test

```bash
cd examples/basic/ && ./check.sh    # docker-gated: compose up nacos, run the self-asserting examples/basic/
```

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Selection never changes | (a) byte-identical or equal document; (b) unparseable document; (c) another source already bound the root's single source slot | Check `_app_governance_nacos`; configure exactly one source |
| `/governance` shows `state: failed`, `seen != applied` | the last published version was rejected; the previous one still serves | Read `error`; fix the document and publish again |
| Startup fails on seed | dataId missing, wrong group/namespace, or auth required without credentials | check `data-id`, `group`, `namespace`, credentials |
| Listener never installs | Nacos unreachable or auth rejected | check server and credentials; install retries in the background |
| Parse error on a dataId with no extension | format inference defaulted to `properties` | set `spring.governance.source.format` |

---

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 1 transport block (`backend`, server, group/namespace, auth/timeout, server options, format) + 1 locator table (`data-id.<root>`) |
| Required | `backend`, `server`, plus `app-name` or at least one `data-id.<root>` entry |
| Quickstart external deps | 1 (Nacos; compose file provided) |
| "Watch out" entries | 2 (version is a content hash, not a server revision) |

Design suspects:

- **No native revision.** Nacos does not expose a revision to the change
  callback, so the version is a content hash. It detects identical re-pushes
  but cannot order two different documents.
- **One source per root, one transport for all.** The adapter shares one Nacos
  client and installs one listener per configured root, matching the "one root,
  one key" rule of the transport package. The number of listeners equals the
  number of roots named in the `data-id` table.
