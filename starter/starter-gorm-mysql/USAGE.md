# starter-gorm-mysql Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). Anchored to [examples/basic/](examples/basic/),
[examples/discovery/](examples/discovery/), [examples/governance/](examples/governance/),
[examples/observability/](examples/observability/), [examples/load/](examples/load/) and
[examples/driver/](examples/driver/). **GORM semantics are [gorm's](https://gorm.io/docs/);
MySQL DSN parameter semantics are [go-sql-driver/mysql's](https://github.com/go-sql-driver/mysql#dsn-data-source-name)**
— this doc covers the binding surface and the go-spring increment (wiring, discovery, TLS, observe, health).

**Activation**: one client bean (named `<name>`) per `spring.gorm.<name>` entry
(`OnProperty` prefix check on `spring.gorm`). The entry's `backend` names this dialect; entries
naming another backend are left to their own starter. No `enabled` key — presence of any entry activates the
starter; with no entries, nothing registers. Shared lifecycle (wrapper, pool, observe plugin, health, per-instance Driver wiring, and the per-key `Common`
table) is documented in [starter-gorm's USAGE](../starter-gorm/USAGE.md) and not repeated here.

---

## 1. Complete worked project

A realistic service: a `primary` instance dialed from a fixed addr, a `cluster` instance resolved
through etcd service discovery, actuator health, and OTel observability. File tree:

```
demo/
├── go.mod
├── main.go
├── dao/
│   └── dao.go
└── conf/
    └── app.properties
```

**go.mod** (deps that matter):

```
module demo

go 1.27

require (
    go-spring.org/spring               v1.3.4
    go-spring.org/starter-gorm-mysql   latest
    go-spring.org/starter-discovery-etcd latest   // etcd discovery backend
    go-spring.org/starter-actuator     latest   // /health + /readyz
    go-spring.org/starter-otel         latest   // trace/metric export
)
```

**main.go**:

```go
package main

import (
    "demo/dao"

    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-otel"
    _ "go-spring.org/starter-discovery-etcd" // registers the etcd discovery backends
    _ "go-spring.org/starter-gorm-mysql"
)

func main() {
    gs.Provide(dao.NewService).As[gs.Rooter]()
    gs.Run()
}
```

**dao/dao.go** — both instances autowired by instance name:

```go
package dao

import (
    "go-spring.org/starter-gorm"
    _ "go-spring.org/starter-gorm-mysql"
)

type Service struct {
    Primary *gormcore.DB `autowire:"primary"` // fixed addr, pool-tuned
    Cluster *gormcore.DB `autowire:"cluster"` // discovery-resolved (etcd)
}

func NewService() *Service { return &Service{} }

func (s *Service) Init() error { // gs InitMethod: table + smoke query on both paths
    if err := s.Primary.AutoMigrate(&KV{}); err != nil {
        return err
    }
    return s.Cluster.Exec("SELECT 1").Error
}
```

**conf/app.properties** — the complete, commented surface:

```properties
# --- primary: fixed addr ------------------------------------------------------
spring.gorm.primary.backend=mysql
spring.gorm.primary.user=root
spring.gorm.primary.password=123456
spring.gorm.primary.addr=127.0.0.1:3306
spring.gorm.primary.db=test
spring.gorm.primary.parse-time=true          # scan DATETIME into time.Time
spring.gorm.primary.max-open-conns=10
spring.gorm.primary.max-idle-conns=5
spring.gorm.primary.conn-max-lifetime=30m
spring.gorm.primary.slow-threshold=200ms

# --- cluster: discovery-resolved (etcd) ----------------------------------------
spring.gorm.cluster.backend=mysql
spring.gorm.cluster.user=root
spring.gorm.cluster.password=123456
spring.gorm.cluster.db=test
spring.gorm.cluster.service-name=mysql-cluster
spring.gorm.cluster.discovery=main    # -> the backend bean from ${spring.discovery.main}
spring.gorm.cluster.conn-max-lifetime=30m  # pool hygiene only; endpoint switches are per round (see §4.3)

# --- etcd discovery center (shared by registration and discovery) -------------
spring.discovery.main.backend=etcd
spring.discovery.main.endpoints=127.0.0.1:2379

# --- actuator (aggregates gorm:mysql:<name> indicators) ------------------------
spring.actuator.addr=:9370

# --- observability --------------------------------------------------------------
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=9464
```

**Bring up the dependencies**:

```bash
docker run -d --name mysql -p 127.0.0.1:3306:3306 \
  -e MYSQL_ROOT_PASSWORD=123456 -e MYSQL_DATABASE=test mysql:8
docker run -d --name etcd -p 127.0.0.1:2379:2379 \
  quay.io/coreos/etcd:v3.5.17 etcd --listen-client-urls http://0.0.0.0:2379 \
  --advertise-client-urls http://127.0.0.1:2379
# Jaeger all-in-one for traces (optional):
docker run -d --name jaeger -p 127.0.0.1:16686:16686 -p 127.0.0.1:4317:4317 jaegertracing/all-in-one:1.76.0
# Register two MySQL instances into etcd (the registrar's key/value layout):
ETCDCTL_API=3 etcdctl put /services/mysql-cluster/a \
  '{"service_name":"mysql-cluster","addr":"127.0.0.1:3306"}'
go run .
```

**Verify**:

```bash
curl -i 127.0.0.1:9370/readyz                 # UP: gorm:mysql:primary + gorm:mysql:cluster
curl -i 127.0.0.1:9370/health                 # aggregated indicators
curl -s 127.0.0.1:9464/metrics | grep db_client_operation_duration
curl -s '127.0.0.1:16686/api/traces?service=demo&limit=1' | grep '"data":\['
```

---

## 2. Assembly & timing

```
import starter-gorm-mysql
  └─ init: gs.Module(gs.OnProperty("spring.gorm"), ...)   — registration in starter.go
gs.Run()
  ├─ OnProperty("spring.gorm") fires; conf.BindByBackend binds the entries whose backend is this dialect, one Config per <name>,
  │    then Config.Validate runs (one of addr or service-name must be set)
  ├─ per instance: newClient (injects *outbound.Runtime; picks Driver by ${driver}) → DefaultDriver.CreateClient:
  │    build(ctx, c, runtime)
  │    ├─ TLS: c.TLS.BuildClient() -> *tls.Config; mysql.RegisterTLSConfig("gstls_<n>", cfg)
  │    ├─ DSN(): user:pass@tcp(addr)/db?params
  │    └─ discovery (service-name set, mesh off): Common.NewPickPool calls runtime.DiscoveryResolver
  │         and runtime.LoadBalance.Chain(resolver, service) for the governed chain + resolver,
  │         resolve the first live endpoint as the SEED, open gorm over it, and hand gormcore an
  │         OpenEndpoint(addr) opener (one mysql.NewConnector + sql.OpenDB per endpoint)
  │    gormcore.Open: gorm.Open over the seed -> applyPoolSQL (per-endpoint pools get it too)
  │       -> observe plugin (db.system=mysql) -> governance: resilience/fault executor callbacks
  │       on service label "gorm:mysql:<service-name|addr>" -> routing ConnPool installed on db.ConnPool AND
  │       db.Statement.ConnPool -> *DB bean
  ├─ if ping: startup probe: gormcore.StartupPing (HealthCheck → Ping, bounded by ping-timeout)
  ├─ Provide *DB .Name(<entry>).Destroy((*DB).Close)
  ├─ when health=true: health indicator "gorm:mysql:<name>" exported as health.Indicator
  └─ DB.Close (SIGTERM): exec.Close (plus txExec.Close for discovery entries) -> TLS deregister -> close every endpoint pool
```

**One query, layer by layer** (with starter-otel imported):
`db.WithContext(ctx).Exec("SELECT 1")` → the resilience callback wrapping `gorm:raw` calls the
observe plugin's `Plugin.Operation(tx, "raw")` to build the `chain.Operation` (name, `db.system=mysql`,
`db.operation`, SQL and access tag; the plugin dry-runs the dialect processor on a session sharing the
statement to obtain the SQL) and passes it explicitly to `chain.Run` (not carried on ctx) → the
executor chain built by `runtime.ExecutorFor` runs: the outbound observe layer at the outermost
position EMITS the signals (the call span (`db.system=mysql`), the call-level
`db.client.operation.duration`, the attempt-level `db.client.attempt.duration`,
`db.client.active_requests`, and one access log record: error → Warn, plain success → Info, success
with SQL → Debug) → the routing ConnPool reads the peer the round picked and checks out a connection
from THAT endpoint's own `*sql.DB` (a retry re-picks, so it can land on another endpoint's pool) →
the driver executes.

**Why one pool per endpoint**: `database/sql` decides which physical connection a statement uses
itself, so a single pool cannot honour a per-round address. The starter therefore opens one
`*sql.DB` per discovered `host:port` (built from the parsed seed DSN with `Addr` swapped, via
`mysql.NewConnector` + `sql.OpenDB`) and routes the statement to the picked endpoint's pool. The
seed is the endpoint gorm is opened over; a call that runs outside any governed round (a warm-up)
uses it. `PrepareStmt` is incompatible with this routing — a cached `*sql.Stmt` is bound to the
endpoint it was prepared on.

---

## 3. Per-key behavior reference

MySQL-specific keys under `spring.gorm.<name>.*` (shared keys are in
[starter-gorm USAGE §3](../starter-gorm/USAGE.md)'s per-key table):

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `driver` | string | `""` | Picks the `Driver` bean by name; empty = the default `DefaultDriver`. | Naming a missing bean → construction fails. |
| `user` | string | — | DSN user part. **Required** (expr `$ != ''`). | Empty → bind-time expr failure. |
| `password` | string | "" | DSN password part. Optional (no expr), no URL-escaping applied (go-sql-driver requires percent-encoding of `:` `/` etc. — escape it yourself). | Auth failure; a password with special chars breaks parsing unless escaped. |
| `db` | string | — | Database name. **Required** (expr `$ != ''`). | Empty → bind-time expr failure. |
| `addr` | string | — | `host:port` inside `tcp(...)`. Required **unless** `service-name` is set. ⚠ In discovery mode the seed endpoint resolved from discovery replaces it (a set addr logs a warning). | Empty with no `service-name` → binding validation error `one of addr or service-name must be set`. |
| `net` | string | "" | DSN network word; empty renders as `tcp`. ⚠ In discovery mode forced to `tcp` — the seed DSN is rebuilt per endpoint. Only meaningful value other than tcp is `unix` (addr = socket path). | Setting `net=udp` etc. → driver dial error. |
| `timeout` | duration | 0 | DSN `timeout=` (dial + auth bound), `time.Duration.String()` format. | 0 = driver default (OS-dependent); too low → intermittent dial failures. |
| `read-timeout` / `write-timeout` | duration | 0 | DSN `readTimeout=` / `writeTimeout=`. | readTimeout < slowest legitimate query → `invalid connection` mid-read. |
| `charset` | string | "" | DSN `charset=`. | Empty = server default (often latin1 on old servers) → mojibake. |
| `parse-time` | bool | **false** | DSN `parseTime=true` only when set. ⚠ Classic gotcha: with the default false, scanning `DATETIME`/`TIMESTAMP` columns into `time.Time` fails (`unsupported Scan`); gorm models with time fields need `parseTime=true`. | Runtime scan errors on every time column. |
| `loc` | string | "" | DSN `loc=`, QueryEscaped (`Asia/Shanghai` → `Asia%2FShanghai`). Only meaningful with `parseTime=true`. | Unset = UTC; TIME_ZONE columns shift surprisingly. |
| `tls.*` | block | off | 6 shared `security` keys (`tls.enabled`, `tls.ca-file`, `tls.cert-file`, `tls.key-file`, `tls.server-name`, `tls.insecure-skip-verify`). When enabled, a `*tls.Config` is registered with the driver as `gstls_<n>` and the DSN gets `tls=gstls_<n>`. ⚠ The DSN's built-in `tls=true`/`skip-verify`/`preferred` short names are **not reachable** through config — the starter always uses its own registered config. Empty `ca-file` falls back to system roots. In discovery mode an unset `tls.server-name` verifies each endpoint against its own host. | Unreadable `ca-file` fails the build (fail-fast). `server-name` unset + addr-as-IP → cert hostname mismatch in verify modes. |

Dialect-specific ⚠ couplings: `parse-time`+`loc` travel together; `addr`+`net` are both dead under
`service-name`; with `tls.enabled=true` the referenced cert files are read at build (construction)
time, so missing/broken material fails immediately.

Config-audit (value tags in this starter): `driver`, `user`, `password`, `net`, `addr`, `db`, `timeout`,
`read-timeout`, `write-timeout`, `charset`, `parse-time`, `loc`, `tls` — all and only the table above.

---

## 4. Verification & fault drills

### 4.1 Baseline

```bash
curl -i 127.0.0.1:9370/readyz                       # both gorm:mysql:* indicators UP
curl -s 127.0.0.1:9464/metrics | grep db_client_operation_duration   # per-op histogram
```

### 4.2 TLS

```properties
spring.gorm.primary.tls.enabled=true
spring.gorm.primary.tls.ca-file=/path/ca.pem
# optional: mTLS and cert hostname override (IP dial / discovery)
# spring.gorm.primary.tls.cert-file=/path/client-cert.pem
# spring.gorm.primary.tls.key-file=/path/client-key.pem
# spring.gorm.primary.tls.server-name=mysql.internal
```

Point `tls.*` at real material and restart; the startup log line
`creating gorm mysql client, addr=... ` comes from `build` — a bad CA file fails *before* any dial.
Verify negotiation server-side: `SHOW STATUS LIKE 'Ssl_cipher'` returns non-empty for TLS sessions.

### 4.3 Discovery failover drill (deregister an endpoint)

1. Register two instances (point the second at another MySQL or the same one with a distinct key):

```bash
ETCDCTL_API=3 etcdctl put /services/mysql-cluster/a '{"service_name":"mysql-cluster","addr":"127.0.0.1:3306"}'
ETCDCTL_API=3 etcdctl put /services/mysql-cluster/b '{"service_name":"mysql-cluster","addr":"127.0.0.1:3307"}'
```

2. Start the app; both keys are in the resolver's endpoint set; every governed round picks one of
   them and runs on that endpoint's own pool.
3. Deregister one endpoint:

```bash
ETCDCTL_API=3 etcdctl del /services/mysql-cluster/b
```

4. The watch pushes a fresh snapshot; the next round picks `a` only, and `b`'s pool is reclaimed
   once it is no longer in the snapshot. A statement in flight on `b` finishes; nothing else is
   routed there.
5. Watch the fire: `docker stop` the MySQL behind the deleted key — new dials succeed against the
   survivor (queries keep returning 200), the `db.client.operation.duration` metric keeps recording,
   and the access log shows no new dial errors after the watch settles.

### 4.4 parseTime drill

Remove `parseTime=true`, run a model with a `time.Time` field → every scan of that column errors with
`unsupported Scan, storing driver.Value type []uint8 into type *time.Time`. Restore the key.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Binding validation error `one of addr or service-name must be set` | Neither key configured | Set `addr` or `service-name`. |
| Startup fails with `startup ping failed` (wrapped as `failed to create gorm client`) | Wrong addr/credentials, or DB down within `ping-timeout` | Fix config or raise `ping-timeout`; this is the fail-fast ping, not a runtime failure. |
| `unsupported Scan ... []uint8 ... time.Time` | `parse-time` default false | Set `parseTime=true` (+ `loc` if needed). |
| Discovery client dials the config `addr`, not the discovery backend's endpoints | `service-name` unset — plain-addr path | Set `service-name` (set `discovery` to the discovery bean name, i.e. the instance name under `spring.discovery`). |
| Discovery dial error `no endpoints` / empty set | Instance name mismatch or no live keys | Check the `discovery` key cites a `spring.discovery.<name>` entry (e.g. `main`) whose `backend` is set; check etcd keys under the prefix. |
| Time values shifted by hours | `loc` unset (UTC default) with `parseTime=true` | Set `loc=Asia/Shanghai` (or your zone). |
| Connection dies mid-slow-query | `read-timeout` smaller than the query | Raise `read-timeout` or tune the query. |
| No db.* spans/metrics/access log | starter-otel not imported | Import starter-otel; the observe plugin is always installed, so with providers present every operation declares its identity. |
| TLS works locally, fails with hostname mismatch in prod | `tls.server-name` unset, addr is an IP | Set `tls.server-name` to the cert's CN. |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Dialect-specific keys | 13 value tags (12 connection keys + the `tls` block; 6 keys inside it; shared keys in gormcore USAGE) |
| Required | 2 (`user`/`db`, expr `$ != ''`) + one of `addr`/`service-name` |
| Quickstart external deps | 1 (MySQL; +etcd for discovery, +Jaeger for traces) |
| "Watch out" entries | 6 (parseTime, password escaping, tls short names unreachable, dead addr/net in discovery, ping passes with bad db, loc coupling) |

Design suspects: `password` is optional (empty string means no-password auth); the driver's
built-in `tls=true`/`skip-verify` modes are unreachable without the full security block;
`parseTime=false` default contradicts the common gorm-with-time-fields setup.
