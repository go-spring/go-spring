# starter-discovery-etcd Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified against
the starter source (`starter.go`, `config.go`, `registry.go`, `discovery.go`,
`registry_test.go`) and the runnable [examples/basic/wiring_test.go/](examples/basic/wiring_test.go/) (`examples/basic/wiring_test.go/check.sh` runs unit
tests plus a docker-compose etcd end-to-end boot). **etcd's own semantics (leases, watches, KV,
auth) are [etcd documentation](https://etcd.io/docs/)** — everything below is go-spring's increment.

**Model**: config is a capability table with a `backend` value (same shape as `spring.lock` /
`spring.gorm`) — each `spring.discovery.<name>.*` entry whose `backend` is `etcd` describes ONE etcd
cluster and becomes ONE backend bean named `<name>` (`starter.go`). The bean implements BOTH
sides of the naming idiom: `registration.Registry` (write — collected by the `discoveryServer` from
the [cloud/governance/controlplane/registration](../../cloud/governance/controlplane/registration) core, imported transitively, which registers into
EVERY configured center across backends) and `discovery.Discovery` (read — consumers cite the bean
name, e.g. `discovery=main`; the bean is lazy, so a pure provider never pays for the read
half). Read and write share the entry's client and key prefix, so they can never diverge. There is
no default/unnamed entry. Registration activates only when `spring.registration.service-name` is set —
a pure consumer app configures only connection entries and registers nothing. Multi-center (dual
registration, cross-backend mixes) is just more entries: configure two entries + service-name and
every center gets the instance. It opens no port — the exported `gs.Server` (in the
cloud/governance/controlplane/registration core) exists purely to plug registration into the app lifecycle.

---

## 1. Complete worked project

A **provider** (this starter + a served endpoint) and a **consumer** (a discovery-aware client
starter resolving through the etcd discovery backend this same starter registers). File tree:

```
demo/
├── go.mod
├── main.go
├── provider.go
└── conf/
    └── app.properties
```

**Prerequisite** (single external dependency): one etcd node —

```bash
docker run -d --name etcd -p 127.0.0.1:2379:2379 \
  gcr.io/etcd-development/etcd:v3.5.15 etcd --listen-client-urls http://0.0.0.0:2379 \
  --advertise-client-urls http://0.0.0.0:2379
curl -fsS http://127.0.0.1:2379/health        # {"health":"true",...}
```

**go.mod**:

```
require (
    go-spring.org/spring                   v1.3.x
    go-spring.org/starter-discovery-etcd    latest
    go-spring.org/starter-redigo           latest   // any discovery-aware client starter
)
```

**main.go**:

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-discovery-etcd"
)

func main() { gs.Run() }
```

**provider.go** — hold the discovery server to drive runtime weight changes (optional):

```go
package main

import (
    "context"

    "go-spring.org/cloud/discovery"
    "go-spring.org/spring/gs"
)

func init() {
    // The discovery bean is named "discoveryServer" and exported as gs.Server.
    // Inject it if you need runtime drain/restore; otherwise omit this file.
    gs.Provide(func(s *registration.Server) *Drainer {
        return &Drainer{srv: s}
    })
}

type Drainer struct{ srv *registration.Server }

// Drain takes the instance out of load-balancing without stopping it:
// rewrites the stored weight on the SAME lease in every center (no
// re-register, no key churn).
func (d *Drainer) Drain(ctx context.Context) error { return d.srv.UpdateWeight(ctx, 0) }
func (d *Drainer) Restore(ctx context.Context) error { return d.srv.UpdateWeight(ctx, 100) }
```

**conf/app.properties** (verbatim from `examples/basic/wiring_test.go/conf/app.properties`):

```properties
spring.app.name=discovery-etcd-example

# One entry per etcd cluster; each enabled entry becomes the backend bean
# "<name>" serving both registration (via the cloud/governance/controlplane/registration core)
# and discovery.
spring.discovery.main.backend=etcd
spring.discovery.main.endpoints=127.0.0.1:2379
spring.discovery.main.ttl=10s
spring.discovery.main.key-prefix=/services/

# The instance to advertise (backend-agnostic, shared by every center;
# switching discovery backends is a blank-import swap, not a config change).
spring.registration.service-name=orders
spring.registration.addr=127.0.0.1:8080
spring.registration.weight=100
spring.registration.metadata.zone=cn-north
spring.registration.metadata.version=v1

# Consumer side: no extra config. Client starters cite the entry's bean name:
# spring.redis.demo.service-name=orders
# spring.redis.demo.discovery=main
```

**Verify** (mirrors `examples/basic/wiring_test.go/check.sh`):

```bash
go run ./examples/basic/wiring_test.go          # logs: registered "orders" at 127.0.0.1:8080
                          #       discovered endpoint=127.0.0.1:8080 weight=100 ...
etcdctl get /services/orders/ --prefix
# /services/orders/orders-127.0.0.1:8080
# {"service_name":"orders","addr":"127.0.0.1:8080","weight":100,"metadata":{...}}
```

---

## 2. Assembly & timing

### 2.1 Bean lifecycle timeline

```
import starter-discovery-etcd (transitively imports starter-discovery)
  ├─ per ${spring.discovery.<name>} entry with backend=etcd (BindByBackend, enabled=true):
  │      gs.Provide(newEtcdBackend).Name("<name>")
  │      Module Condition: OnProperty("spring.discovery") — a table any backend may populate
  │      .As[discovery.Discovery]().As[registration.Registry]() + Destroy(Close)
  │
  ├─ cloud/governance/controlplane/registration core: gs.Provide(NewServer).Name("discoveryServer")
  │      Condition: OnProperty("spring.registration.service-name")      [starter-discovery/starter.go]
  │      Registries []registration.Registry — the container collects EVERY backend
  │      bean's registry (etcd, zookeeper, ... mixed) by slice injection
  │
gs.Run()
  ├─ bind: ${spring.discovery} → one EtcdConfig per backend=etcd entry (BindByBackend;
  │        an entry without `backend` fails here with `backend is required`);
  │        ${spring.registration} → Server.Config field
  ├─ newEtcdBackend (per entry): clientv3.New; when ping=true a Status probe
  │      on endpoints[0] — unreachable/misauthed cluster FAILS STARTUP here,
  │      not on first Register; once per entry                      [starter.go]
  ├─ discovery half of each backend (lazy) resolves on the entry's client at first use
  ├─ Runners start → readiness signal fires
  ├─ discoveryServer.Run: validate service-name/addr + ≥1 registry
  │      wait <-sig.TriggerAndWait()  (ready-gate: register only after ALL servers up)
  │      Register into EVERY center → log `registered "orders" at ... in N discovery center(s)`
  ├─ steady state: per-center keep-alive goroutine renews the lease (clientv3 ≈ TTL/3)
  └─ SIGTERM: PreStop deregisters FIRST (before pre-stop delay, before servers stop)
         → discovery stops handing the instance out while in-flight drains
         Stop is an idempotent fallback                  [starter-discovery/starter.go]
```

Design rationale (source comments): registration is keyed to app readiness because "the instance
is published once the application is ready ... That ordering is what makes a rolling restart
lossless" (`starter-discovery/starter.go`); crash safety never depends on Deregister — the lease
TTL removes dead keys "self-healing without a reaper" (`starter.go`).

### 2.2 Registration write semantics

- Key = `<key-prefix><service-name>/<instance-id>`, id = configured `id` else
  `<service-name>-<addr>` — restarts replace the same key (`registry.go`).
- Value = JSON `instanceValue{service_name, addr, weight, metadata}` (`registry.go`).
- A negative weight at Register is normalized to 1; **0 passes through as the drain signal** on
  both write paths, so `weight=0` in config registers a drained instance (`registry.go`).
- `Register` = Grant(TTL seconds) → `Put(key, val, WithLease)` → `KeepAlive` goroutine that must
  drain the renewal channel or the lease dies (`registry.go`). Re-registering the same
  instance retires the old lease first (`registry.go`).
- `ttlSeconds()` rounds sub-second values up and clamps to ≥1s; `TTL<=0` silently becomes 15s
  (`config.go`).

### 2.3 DISCOVERY path (consumer side)

`etcdDiscovery.Resolve` (`discovery.go`):

1. The first Resolve of a service takes a **full snapshot** (`Get` + `WithPrefix`, bounded by the
   caller's ctx) and caches it, then starts a background watcher
   (`clientv3.Watch(bgCtx, prefix, WithPrefix())`).
2. Every etcd event on the watch channel triggers a **fresh full snapshot** (not a delta) stored
   into the cache; a failed refresh keeps the stale one — stale addresses are safer than none.
3. Later Resolve calls are in-memory copies of the cached (unfiltered) set; the consumer
   passes the fixed scheme to `discovery.NewResolver` and the metadata
   selector via `discovery.FilterByMetadata` per read.
4. Each KV is decoded from the registry's JSON; `Healthy` is always true — **key existence IS the
   health signal** (lease expiry deletes the key) (header comment lines 29-32). A malformed
   payload is skipped with a Warn, not a broken snapshot.
5. `Services` enumerates service names from the key layout.

Downstream, a loadbalance `Pool` consumes these snapshots and applies **weight-0 filtering** on
every Pick: `excludeDrained` drops `Weight == 0` endpoints, falling back to the full set when
every endpoint is drained so an unnormalized snapshot cannot blackhole the pool
(`cloud/governance/dataplane/outbound/loadbalance/pool.go:97-99,122-135`).

### 2.4 DRAIN path — UpdateWeight(0)

`Server.UpdateWeight(ctx, 0)` (starter-discovery `starter.go`) → guard: never-registered →
error `discovery: instance not registered yet` → `etcdRegistry.UpdateWeight` per center
(`registry.go`):

- Looks up the `hold` (leaseID + last payload) for the key; no hold → explanatory error
  (`registry.go`; unit-tested in `registry_test.go`).
- Marshals the **full instanceValue** with the new weight and `Put`s it **on the existing lease**
  (`clientv3.WithLease(h.leaseID)`) — "no lease is granted, revoked or re-kept-alive, so the
  instance never disappears from discovery mid-update and watchers simply see a new value for the
  same key" (`registry.go`).
- Unlike Register, `UpdateWeight` passes **0 through untouched** (only Register clamps) — 0 reaches
  the stored JSON and thus the consumer pool's `excludeDrained`.

Consumers observe it purely through WATCH: the etcd event → snapshot → `endpointsKey` changes
(weight is in the key) → push → pool filters the 0-weight endpoint on every strategy. Restore with
`UpdateWeight(ctx, 100)`. The same-lease hot-reload is proven end-to-end against a live etcd in
`registry_test.go` `TestUpdateWeightHotReloadLive` (watch distribution flips 9:1 → 1:9
with no Register call).

### 2.5 TTL / keep-alive mechanics — and the known fragility

- One lease per instance per center, TTL in whole seconds (default 15s; examples/basic/wiring_test.go 10s). The
  keep-alive goroutine exists solely to drain clientv3's renewal channel — "the returned channel
  must be drained or the lease will not be renewed" (`registry.go`). Renewal cadence is
  clientv3's (≈ TTL/3), not configurable here.
- **Keep-alive loss self-heals**: if the lease dies server-side (etcd restart/compaction, lease
  revoked out-of-band), the keep-alive channel closes and the watcher goroutine re-runs the
  publish step (re-grant lease + re-put the last payload) with exponential backoff (base 1s
  doubling, capped at 1min) until the instance is registered again — the entry always comes back
  without operator action (`watchKeepAlive`, `registry.go`).
- Deregister = cancel keep-alive + revoke lease (deletes the key immediately, no TTL wait)
  (`registry.go`). Failed deregister on shutdown logs a Warn and leaves the key to TTL expiry
  (starter-discovery `starter.go`).

---

## 3. Per-key behavior reference

### 3.1 `${spring.discovery.<name>.*}` — per-cluster entry (`config.go`)

One entry per etcd cluster; the entry name is yours to choose and becomes the backend bean
`<name>`. Any entry under the table activates the module (`OnProperty("spring.discovery")` is a
prefix check, so another backend's entry activates it too); only entries whose `backend` is
`etcd` are bound via `BindByBackend[EtcdConfig]` and, when `ping=true`, probed at boot. An entry
naming another backend is never validated against this table.

| key | type | default | behavior / interactions | misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `backend` | string | — | Required on every entry; `etcd` selects this starter. One name is one entry across all backends, so bean names cannot collide between backends. | unset: startup fails with `backend is required`, naming the entry; another backend's value → not this starter's entry (nothing is built here) |
| `enabled` | bool | true | Set `false` to turn the entry off without deleting it: no client, no registration, no discovery, no health indicator. | `false` → the entry contributes no beans; registration still goes to the other centers |
| `endpoints` | []string | — | Required per entry. With `ping=true`, probed at boot: `Status` on `endpoints[0]`. | unset: entry fails construction (`endpoints is required`); unreachable with `ping=true`: startup fails `discovery-etcd: startup probe failed` (`starter.go`) |
| `username` / `password` | string | "" | etcd auth credentials. | auth-enabled cluster without them → (with `ping=true`) probe fails at startup |
| `dial-timeout` | duration | 5s | Bounds client dial AND the `ping=true` startup probe timeout. | too low → flaky startup failures on slow networks |
| `ttl` | duration | 15s | Lease TTL; rounded up to whole seconds, min 1s. ⚠ `<=0` silently becomes 15s, not a bind error. | too long delays crash-eviction to ~TTL; 0 does not disable anything |
| `key-prefix` | string | `/services/` | Prepended to every key (read AND write share it). ⚠ must equal the entry the consumer cites — the coupling is documented but never validated. | mismatch → provider registers, consumers resolve nothing, both "succeed" |
| `tls.*` | security | off | Shared `cloud/security` sub-table: `enabled`, `cert-file`, `key-file`, `ca-file`, `server-name`, `insecure-skip-verify`. | wrong CA → (with `ping=true`) startup probe failure |
| `ping` | bool | false | Probes the cluster once at construction (`Status` on `endpoints[0]`) and fails startup if unreachable. Off by default so a cluster that is not up yet does not block boot; connectivity surfaces on first use. | — |
| `ping-timeout` | duration | `1500ms` | Budget of the `ping` startup probe: one dial, TLS handshake, auth and a trivial request. Raise it only for a genuinely slow handshake; a server that is not up yet is a reason to leave `ping` off. | Too small → boot fails on a slow handshake; huge → slow boot when the server is down. |
| `health` | bool | true | Contributes a `health.Indicator` bean named `discovery-etcd:<name>` probing `endpoints[0]` (same check as the startup probe). Only instantiated when a collector (e.g. starter-actuator) autowires it. | `false` → the cluster's health is invisible to readiness probes |

Two entries = two centers = dual registration (the discoveryServer registers into both). Mixing
backends (an etcd entry + a zookeeper entry in one app) works identically — the registry
collection is backend-agnostic.

### 3.2 `${spring.registration.*}` — the advertised instance (starter-discovery `config.go`)

| key | type | default | behavior / interactions | misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `service-name` | string | "" | Logical name; becomes the key segment and the name consumers resolve/watch. **Its presence is the registration intent signal** — set registers into every center, unset = pure consumer. | empty → pure consumer; set without any center entry → Run error `discovery: ${spring.registration.service-name} is set but no discovery center is configured` |
| `addr` | string | "" | Advertised `host:port`. Never guessed. | empty with service-name set → same Run error; Register also `RequireField`s it (`registry.go`) |
| `id` | string | "" | Instance id override; empty derives `<service-name>-<addr>` so restarts replace the same key. ⚠ duplicate ids across processes overwrite each other's lease holds. | same name+addr in two processes → one entry, lease ping-pong |
| `weight` | int | 100 | Stored weight; negative normalized to 1 at write time (`registry.go`). 0 = drained, honored from startup. | negative weight silently becomes 1 rather than erroring |
| `metadata` | map[string]string | empty | Arbitrary attributes (zone, version); `scheme` is the reserved key driving consumer-side scheme filtering (`discovery.go`). | wrong `scheme` value → instance filtered out of scheme-scoped queries |

### 3.3 Discovery — cite the entry's bean name (no config)

There is no discovery configuration path. Every enabled entry's backend bean IS a
`cloud/discovery.Discovery` named `<name>` on the entry's shared client (`starter.go`).
Client starters cite that bean name (`spring.http-client.instances.<n>.discovery=main`).
The bean is lazy — a pure provider never resolves, never pays for the read half. A pure consumer
configures only connection entries (no `service-name`/`addr`) and registers nothing.
Multi-cluster discovery is just multiple entries: cite whichever entry's cluster you want to read
from — it need not be one you register into.

---

## 4. Verification & fault drills

All drills use `etcdctl` (or `curl` v3 API) against the §1 stack. Keys:
`/services/orders/orders-127.0.0.1:8080`.

1. **Register → resolve**: `go run .` (examples/basic/wiring_test.go mode) logs `registered "orders" at 127.0.0.1:8080`
   then `discovered endpoint=127.0.0.1:8080 weight=100 metadata=map[...]` — the full
   register→discover loop in one process (`examples/basic/wiring_test.go/main.go:86-111`). Raw view:

   ```bash
   etcdctl get /services/orders/ --prefix
   # value JSON: {"service_name":"orders","addr":"...","weight":100,...}
   ```

2. **Weight-0 drain + restore**: run the examples/basic/wiring_test.go with `-manual`, then call `UpdateWeight(ctx, 0)`
   (via the §1 Drainer). Same key, new JSON, same lease:

   ```bash
   etcdctl get /services/orders/orders-127.0.0.1:8080    # "weight":0
   # a consumer pool's next watch snapshot drops the endpoint (excludeDrained)
   # restore: UpdateWeight(ctx, 100) → weight back, endpoint re-enters rotation
   ```

   Live-asserted in `TestUpdateWeightHotReloadLive` (`registry_test.go:134-213`).

3. **Manual weight edit vs in-process state**: `etcdctl put /services/orders/orders-127.0.0.1:8080
   '{"service_name":"orders","addr":"127.0.0.1:8080","weight":7}'` (without a lease — key becomes
   permanent!). Watchers see weight 7, but a later in-process `UpdateWeight` overwrites it (suspect
   #6), and the manual key never expires on crash. Drill to understand, not to operate.

4. **Graceful shutdown deregister**: `kill <pid>` → PreStop revokes the lease → key gone instantly:

   ```bash
   etcdctl get /services/orders/ --prefix     # empty
   ```

5. **Crash / TTL expiry (instance loss)**: `kill -9 <pid>` → no revoke; key vanishes ~TTL after
   the last keep-alive renewal (default 15s, examples/basic/wiring_test.go 10s). Watch it happen:

   ```bash
   etcdctl watch /services/orders/ --prefix   # a DELETE event for the key fires at expiry
   ```

6. **Lease death self-healing**: restart the etcd container (or
   `etcdctl lease revoke <id>` found via `etcdctl get <key> -w json | jq .kvs[0].lease`) while the
   app runs: the key disappears after TTL, then the registry's keep-alive watcher re-runs the
   publish step with backoff and the key comes back (`watchKeepAlive`, `registry.go`) — no
   operator action, no process restart. Consumers see a brief eviction via watch, then the
   endpoint returns.

7. **Refresh degradation**: block etcd briefly (e.g. iptables drop 2379) after a service is cached:
   the refresh Get fails → Warn `discovery-etcd: refresh %q failed (keeping stale snapshot)` and the
   stale snapshot keeps serving — "stale addresses are safer than none"; the cache refreshes when
   events resume.

8. **Bad cluster fail-fast**: set an entry's `endpoints=127.0.0.1:9999` and `ping=true`, boot →
   startup fails with `discovery-etcd: startup probe failed for 127.0.0.1:9999` (`starter.go`) —
   not a silent runtime gap.

Runtime logs carry tag `_app_discovery_etcd`: `creating etcd discovery`, `registering service=...`,
`registered %q at %s`, `deregister %q` (Warn on failure), `registered etcd discovery backend
name=...`. Tune via `logger.<name>.tag=_app_discovery_etcd`.

Observability: registration and discovery emit OTel metrics through the global providers — a no-op unless `starter-otel` is imported. `register`, `deregister` and `update_weight` each produce a client span plus a `discovery.operation.duration` record labelled `system`/`operation`/`service`/`status`; `discovery.registration.attempts_total` counts attempts by `reason` and `status`; the `discovery.instance.registered` gauge reads 1 while this instance is published and 0 while it is not, so a failed self-heal lands there instead of only in a log line. The discovery half reports every background cache sync to `discovery.sync_total` and keeps `discovery.cache.age_seconds` (seconds since the snapshot was last confirmed fresh), so a dead watch shows a climbing age rather than a silently stale address list. `reason` is `initial` for the first publish and `self_heal` for the background re-registration.

---

## 5. Troubleshooting

| symptom | cause | fix |
|---------|-------|-----|
| startup error `discovery: ${spring.registration.service-name} and ${spring.registration.addr} are required` | `service-name` set but `addr` unset | set both (starter-discovery `starter.go`) |
| startup error `... is set but no discovery center is configured` | `service-name` set but no `spring.discovery.<name>` entry | add at least one entry with `backend=etcd` and `endpoints` |
| startup error naming an entry with `backend is required` | a `spring.discovery.<name>` entry omits `backend` | add `spring.discovery.<name>.backend=etcd` (or the backend you meant); the error names the entry |
| startup error `startup probe failed` (only with `ping=true`) | etcd unreachable / wrong TLS / missing auth | fix the entry's `endpoints`/`tls.*`/credentials; the probe proves them at boot |
| provider runs fine, consumers resolve nothing | `key-prefix` differs between the entry the provider registers into and the entry the consumer cites | align both (default `/services/`); the mismatch is never validated |
| consumer cites `main` and gets no such bean | entry named differently, entry missing, or its `backend` is not `etcd` / `enabled=false` | the bean name is the bare entry name; check the exact key and `backend` |
| instance briefly vanishes then returns | lease died (etcd restart, out-of-band revoke) and the self-healing loop re-registered | nothing to do — self-heals (drill 6); check etcd health if it recurs often |
| consumer keeps routing to a drained instance | pool saw only weight-0 endpoints and fell back to full set (`pool.go:97-99`), or snapshot stale | check whether ALL endpoints are drained; verify the watch delivered the 0-weight snapshot |
| restart leaves stale duplicate key | prior manual `etcdctl put` created a lease-less key that never expires | delete manual keys; never hand-write instance keys |
| `discovery: instance not registered yet` on UpdateWeight | called before Run registered (or Run failed) | call after the `registered` log line |
| two processes, one etcd key | same name+addr → same derived id | set distinct `spring.registration.id` |
| `skip malformed instance` Warn in consumer logs | non-JSON value under the service prefix | remove the offending key (manual write, wrong-tool write) |

---

## 6. Design health

| metric | value |
|--------|-------|
| config keys | 8 per entry (incl. `backend` and shared `tls.*`) + 5 instance (`spring.registration.*`) |
| required | 2 at bind per entry (`backend`, `endpoints`) + 2 at Run (`service-name`, `addr`) — registration only |
| quickstart external deps | 1 (etcd; docker-gated in examples/basic/wiring_test.go) |
| "watch out" entries | 6 |

Suspect ledger (updated for the backend-value model):

1. `key-prefix` coupling between the entry the provider registers into and the entry the consumer
   cites is documented but never validated (within one entry the two halves share one prefix; a
   cross-entry mismatch remains possible).
2. ~~Lease keep-alive death = silent disappearance~~ RESOLVED: the keep-alive watcher re-registers
   with exponential backoff (`watchKeepAlive`, `registry.go`).
3. Background refresh errors are logged but a permanently dead etcd keeps serving the stale snapshot.
4. `ttl<=0` silently becomes 15s instead of a bind-time error.
5. README weight row implies config `weight:=0` drains — it never stores 0 (clamped to 1); drain
   is `UpdateWeight`-only.
6. Manual weight edits at the registry are visible to watchers but a later in-process
   `UpdateWeight` overwrites them (no reconciliation).
