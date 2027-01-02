# starter-discovery-k8s Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified against the
starter source (`starter.go`, `config.go`, `dns.go`, `endpointslice.go`) and the runnable
[examples/basic/](examples/basic/) (unit tests + boot smoke in `check.sh`; full end-to-end needs a live cluster).
**Kubernetes' own semantics (Services, EndpointSlices, DNS, readiness) are
[Kubernetes documentation](https://kubernetes.io/docs/concepts/services-networking/)** — everything below is
go-spring's increment.

**Activation**: one `spring.discovery.<name>` entry with `backend=k8s` becomes one backend bean named
`<name>`, the bare instance name (`starter.go:50-83`). This starter is **discovery-only**: inside a cluster the platform already registers every
Pod behind a Service, so it contributes no write side and does not read the family-wide
`${spring.registration.service-name}` / `.addr` keys.

**Two modes** (`Config.Mode`, `config.go:70-71`):

| mode | mechanism | freshness | needs | metadata |
|------|-----------|-----------|-------|----------|
| `dns` (default) | headless-Service SRV/A lookup, cached per `refresh-interval` | `refresh-interval` (default 10s) | cluster DNS only, no RBAC | SRV weight only |
| `endpointslice` | client-go informer on EndpointSlices | real-time (watch events) | client-go + get/list/watch RBAC | zone, ready state |

---

## 1. Complete worked project

Two sides: a **provider** (any Deployment behind a headless Service — Kubernetes itself does the registering)
and a **consumer** (a Go-Spring app that resolves the Service through this starter). File tree:

```
demo/
├── go.mod
├── main.go
├── conf/
│   └── app.properties
└── deploy/
    ├── demo-service.yaml    # provider: Deployment + headless Service "demo"
    ├── consumer.yaml        # consumer Deployment
    └── rbac.yaml            # only for endpointslice mode
```

**go.mod**:

```
require (
    go-spring.org/spring                v1.3.x
    go-spring.org/starter-discovery-k8s  latest
    go-spring.org/starter-redigo        latest   // the consuming client (any discovery-aware starter works)
)
```

**main.go**:

```go
package main

import (
    _ "demo/conf"

    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-discovery-k8s"
    _ "go-spring.org/starter-redigo"
)

func main() { gs.Run() }
```

**conf/app.properties** — one k8s backend plus a Redis-style client consuming it:

```properties
spring.app.name=demo-consumer

# The entry "main" under spring.discovery (backend=k8s) declares the bean "main",
# which is the name a client's `discovery:` field references.
spring.discovery.main.backend=k8s
spring.discovery.main.mode=dns                 # or: endpointslice
spring.discovery.main.namespace=default
# dns SRV mode: port-name "grpc" queries _grpc._tcp.demo.default.svc.cluster.local
spring.discovery.main.port-name=grpc
spring.discovery.main.cluster-domain=cluster.local
spring.discovery.main.refresh-interval=5s      # dns re-resolve period
# endpointslice mode extras:
#   spring.discovery.main.kubeconfig=           # empty = in-cluster ServiceAccount
#   spring.discovery.main.resync-period=0       # 0 = event-driven only

# Consumer: a redigo client whose addresses come from the backend above.
spring.redis.demo.backend=redigo
spring.redis.demo.service-name=demo
spring.redis.demo.discovery=main
spring.redis.demo.conn-max-lifetime=30s           # short-lived conns follow endpoint churn
```

(The examples/basic/ app demonstrates the direct form — the injected `main` backend bean then `Resolve("demo")` —
which is what every client starter does under the hood; see `examples/basic/main.go:77-92`.)

**Provider manifests** (verbatim from `examples/basic/deploy/demo-service.yaml`): a 2-replica Deployment with a
readiness probe and a `clusterIP: None` Service with a named port `grpc`. Headless is required for dns
mode — a normal Service resolves to the ClusterIP, not per-Pod records.

**Verify** (inside a cluster, mirroring `examples/basic/README.md` + `check.sh`):

```bash
kubectl apply -f deploy/demo-service.yaml
kubectl apply -f deploy/rbac.yaml                  # endpointslice mode only
kubectl apply -f deploy/consumer.yaml
kubectl logs deploy/discovery-k8s-example -f
# expect one line per ready Pod: "endpoint addr=10.x.x.x:80 healthy=true zone="
```

Out-of-cluster development: set `kubeconfig=/home/me/.kube/config` and `mode=endpointslice`;
dns mode needs cluster DNS, so outside a cluster resolve fails with a lookup error (the examples/basic/
treats this as a warning and exits cleanly — `examples/basic/main.go:83-90`).

---

## 2. Assembly & timing

Lifecycle (all in `starter.go`):

1. **Bean-registration phase**: `gs.Module(gs.OnProperty("spring.discovery"), ...)` runs
   `conf.BindByBackend` over `${spring.discovery}`, keeps only the entries whose `backend` is
   `k8s`, and provides one named bean per entry — `<name>` — with `Destroy(destroyBackendBean)`
   (`starter.go:50-83`). Declaring happens before any client starter's bean
   constructor runs, so a client may cite `<name>` in its own config without racing the declaration.
2. **Construction is deferred to injection time** (`newBackendBean`, `starter.go:125-135`): a backend is built
   only when something cites its bean name. An unreachable API server therefore fails the
   first injection, not startup ordering. The config rules (`Config.Validate`: dns mode needs
   `port-name` or `port`) fail earlier, when the entry binds.
3. One name under `spring.discovery` is one entry, whatever its `backend`, so two entries can never yield the same bean name; a duplicate bean name is still rejected by the container, never silently shadowed.
4. Shutdown calls the bean destructor, which invokes `Close` only on backends implementing `io.Closer`
   (`starter.go:107-121`): dns backends hold nothing, informer-backed ones stop their watches.
5. Logs: `creating k8s discovery backend` (Debug, fields `name`/`namespace`, `starter.go:126`);
   informer warnings `informer handler registration failed...` (`endpointslice.go:197`) and
   `refresh from the informer cache failed...` (`endpointslice.go:229`). Every line carries this starter's own tag `_app_discovery_k8s`, so it is tuned
   independently of the main log via `logger.<name>.tag=_app_discovery_k8s`.

### 2.1 Freshness — endpointslice mode (the interesting one)

There is no public `Watch`: freshness is internal to the backend, which caches one snapshot per Service
(`esEntry`). `Resolve` (`endpointslice.go:125-145`):

1. The first `Resolve` of a name pays the **seed list** — one `EndpointSlices.List` filtered by the label
   selector `kubernetes.io/service-name=<name>` (`endpointslice.go:116-118, 147-160`) — then starts a scoped
   informer goroutine.
2. The informer factory is built with the namespace and the same label selector, and with
   `ResyncPeriod` (`endpointslice.go:178-190`).
3. Handlers only **signal** (non-blocking enqueue into a cap-1 channel); the goroutine owns all writes to the
   entry (`endpointslice.go:189-208`).
4. `WaitForCacheSync` gates the snapshot; on failure the backend logs a warning and keeps serving seed/stale
   snapshots forever rather than erroring every later call (`endpointslice.go:212-220`).
5. Each add/update/delete recomputes from the lister cache: slices → `slicesToEndpoints` (port per
   `pickPort`, `Healthy = Conditions.Ready == nil || *Ready`, `zone` into Metadata) → sort by address
   (`endpointslice.go:232-246, 280-305`).
6. `Resolve` later returns the cached set directly, READ-ONLY by contract (the
   caller must not assign, reorder, append or write Metadata); narrowing is the
   consumer's (a fixed scheme at construction, `discovery.FilterByMetadata` per
   read), so `e.eps` holds the FULL unfiltered set (`endpointslice.go:65-72`).
7. `Close` stops every tracked watch — a shutdown safety net for a consumer that never let go
   (`endpointslice.go:263-276`, wired as the bean destructor).

Downstream, a client starter builds a `discovery.Resolver` from the backend
(`discovery.NewResolver(ctx, backend, serviceName, scheme)`, `cloud/discovery/discovery.go:201`) — a plain
`func(ctx context.Context) ([]Endpoint, error)` (`cloud/discovery/discovery.go:169`) that a loadbalance `Pool` calls per pick.
That is the "endpoint push" into client connection pools.

### 2.2 Freshness — dns mode

No push exists, so the snapshot is cached with a TTL: `Resolve` re-fetches only when the cached set is nil or
older than `RefreshInterval` (`dns.go:97-135`). A **failed refresh serves the stale snapshot** and only errors
when there is nothing cached yet (`dns.go:118-131`). SRV records carry per-endpoint weight
(`dns.go:154-171`); A records pair each IP with the configured `port` and mark endpoints healthy
(`dns.go:174-189`) — a headless Service publishes records only for ready addresses. Both paths sort by address
for a stable snapshot (`dns.go:193-196`).

### 2.3 REMOVAL / drain path

Kubernetes has no `UpdateWeight`; draining a Pod is the platform's job and flows through the same snapshot:

- **Scale down / pod delete** → EndpointSlice shrinks → informer delete event → recompute → the
  address disappears from the snapshot → the client pool stops picking it.
- **Readiness flips false** (probe failure) → the endpoint stays in the slice but `Conditions.Ready`
  becomes false → `Healthy=false` → excluded by `discovery.Allows` at pick time
  (`endpointslice.go:290`). dns mode instead sees the record
  disappear (headless DNS publishes ready addresses only, `dns.go:85-90`), after a `refresh-interval` lag.
- Weight semantics: only SRV records carry weight (`dns.go:164`); `Weight == 0` there is subject to the
  pool's soft-drain filter (`cloud/governance/dataplane/outbound/loadbalance/pool.go:252-266`).

---

## 3. Configuration reference

All keys live under `${spring.discovery.<name>}`; the entry belongs to this starter only when
`backend=k8s`, and the bare instance name is the bean name `<name>`. Verified against `config.go:45-85`.

| key | type | default | behavior | misconfiguration consequence |
|-----|------|---------|----------|------------------------------|
| `backend` | string | — (required) | implementation of the entry; `k8s` hands it to this starter, any other value to its own starter (never validated against this Config) | missing or empty: startup fails with `backend is required`, naming the entry |
| `mode` | string | `dns` | `dns` or `endpointslice` | anything else: fails at bind time (`expr` rejects it, `config.go:52`) |
| `namespace` | string | `default` | namespace of the target Service | resolve finds nothing (empty endpoint set, not an error) |
| `port-name` | string | `` | dns: SRV query `_<port-name>._tcp.<fqdn>`; endpointslice: match slice port by name | wrong name: dns mode returns lookup error / slice skipped (`endpointslice.go:313-320`) |
| `port` | int | `0` | numeric port when `port-name` empty | ⚠ dns mode with **both** `port-name` and `port` empty fails startup (`config.go:98-100`); `0` in endpointslice mode falls back to the slice's sole port (`endpointslice.go:323`) |
| `cluster-domain` | string | `cluster.local` | FQDN suffix in dns mode | wrong domain → NXDOMAIN on every resolve; **ignored** in endpointslice mode |
| `refresh-interval` | duration | `10s` | dns snapshot TTL | `0` behaves as `10s` (`dns.go:98-101`); ignored in endpointslice mode |
| `kubeconfig` | string | `` | endpointslice auth; empty = in-cluster ServiceAccount | out-of-cluster with empty value → error `load in-cluster config failed (set kubeconfig ...)` (`endpointslice.go:101-106`); ignored in dns mode |
| `resync-period` | duration | `0` | informer periodic resync | `0` = event-driven only; ignored in dns mode |

Couplings: dns mode needs a **headless** Service (a ClusterIP Service resolves to one virtual address);
endpointslice mode needs the RBAC of `deploy/rbac.yaml` (get/list/watch on `discovery.k8s.io/endpointslices`).
The client's `discovery:` field must equal the bean name, which is the bare instance name — `main` for `spring.discovery.main`.

Do **not** set `${spring.registration.service-name}` / `.addr` expecting registration: this backend contributes no
write side, and with no write-side backend configured at all the discovery core fails startup with
`no discovery center is configured` rather than publishing nothing silently.

---

## 4. Verification & failure drills

Prereq: `kubectl` with a dev cluster; provider applied per §1.

1. **Endpoints appear**: `kubectl logs deploy/discovery-k8s-example` — one `endpoint addr=...` per ready
   Pod; endpointslice mode also prints `zone=` when the cluster is zone-aware.
2. **Scale up/down**: `kubectl scale deploy/demo --replicas=4` → within seconds endpointslice mode
   pushes 4 addresses; `--replicas=1` → the removed addresses vanish from the next snapshot.
3. **Instance loss (TTL analogue)**: `kubectl delete pod -l app=demo --grace-period=0` — the Pod's
   endpoint leaves the EndpointSlice via the kube-controller-manager, the informer fires, the pool stops
   picking the address. In dns mode the same change surfaces only after `refresh-interval`.
4. **Not-ready drain (weight=0 analogue)**: break the readiness probe
   (`kubectl patch deploy/demo -p '{"spec":{"template":{"spec":{"containers":[{"name":"demo","readinessProbe":{"tcpSocket":{"port":9999}}}]}}}}'`)
   → rolling Pods turn not-ready → endpointslice mode shows `healthy=false` (excluded by Allows);
   dns mode drops the record entirely.
5. **Watch channel hygiene**: stop the consumer — the bean destructor calls `Close`, stopping every informer
   even if a consumer leaked its snapshot (`starter.go:107-121`, `endpointslice.go:263-276`).
6. **Boot fail-fast (endpointslice)**: run out-of-cluster without `kubeconfig` → error naming the fix at
   first injection. Unit-test coverage: `dns_test.go`, `endpointslice_test.go` (fake resolver + fake
   clientset exercise resolve, port selection, ready/zone metadata, cache refresh — this is what `check.sh`
   actually asserts).

Runtime logs all carry the tag `_app_discovery_k8s` (`log.RegisterAppTag("discovery", "k8s")`,
`starter.go:89`); tune verbosity via `logger.<name>.tag=_app_discovery_k8s`. This starter emits a trace-free
metric-only read side (`discovery.sync_total` / `discovery.cache.age_seconds`, `cloud/discovery/observe.go`);
clients observe through their own pools.

---

## 5. Troubleshooting

| symptom | cause | fix |
|---------|-------|-----|
| `resolve "demo" failed ... lookup demo...: no such host` | not in a cluster / wrong `cluster-domain` / Service not headless | run in-cluster, fix domain, set `clusterIP: None` |
| `resolve` returns empty, no error | wrong `namespace`, or no ready endpoints | check `kubectl get endpointslices -l kubernetes.io/service-name=demo` |
| startup fails `backend is required` | a `spring.discovery.<name>` entry has no `backend` | set `spring.discovery.<name>.backend` (`k8s` for this starter) |
| startup error `dns mode requires port-name (SRV) or port` | neither `port-name` nor `port` set | set one (`config.go:98-100`) |
| error `in-cluster config` | endpointslice mode outside a cluster | set `kubeconfig` (`endpointslice.go:101-106`) |
| `informer handler ... failed` / `cache sync ... failed` in logs | RBAC denied, or API server unreachable at watch start | apply `deploy/rbac.yaml`, check connectivity; the backend keeps serving the seed snapshot meanwhile (`endpointslice.go:197, 229`) |
| endpoint stuck after scale change (dns mode) | snapshot TTL lag | lower `refresh-interval`, or switch to `endpointslice` |
| slice with multiple unnamed ports yields nothing | `pickPort` cannot choose (`endpointslice.go:323`) | set `port-name` or `port` |
| `:0` addresses never appear | a portless slice is skipped, not emitted with 0 | set `port-name` matching the Service port name |

---

## 6. Design health

| metric | value |
|--------|-------|
| config keys | 9 |
| required | 1 (`backend`) + 1 mode-conditional (`port-name` **or** `port` in dns mode) |
| quickstart external deps | 1 (a Kubernetes cluster) |
| "notes/gotchas" | 4 |

Suspect ledger:

- dns vs endpointslice differ in drain fidelity (not-ready → Healthy=false vs record gone) — inherent
  to DNS; documented, not fixable.
- A failed dns refresh silently serves the stale snapshot; only the first fetch errors
  (`dns.go:118-131`). Deliberate (a blip must not empty a pool), but it means a permanently broken DNS
  setup looks healthy once seeded.
- `port`-only endpointslice config silently depends on slices having exactly one port
  (`endpointslice.go:323`) — a multi-port Service misconfigures quietly.
