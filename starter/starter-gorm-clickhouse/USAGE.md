# starter-gorm-clickhouse Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `config.go`, `starter_test.go`) and the runnable
examples: [examples/load/](examples/load/), [examples/governance/source.go](examples/governance/source.go), [example-otel/](example-otel/)
(docker-gated `check.sh`). **ClickHouse connection semantics are the driver's** —
[ClickHouse/clickhouse-go/v2](https://github.com/ClickHouse/clickhouse-go/v2) via
[gorm.io/driver/clickhouse](https://github.com/go-gorm/clickhouse); GORM semantics are
[gorm's](https://gorm.io/docs/). Shared wrapper lifecycle, pool/observe/health wiring and per-instance
Driver wiring live in [gormcore](../starter-gorm/USAGE.md) and are not repeated here.

**Activation**: one `*gormcore.DB` bean named `<entry>` (plus a paired `health.Indicator`) per entry
under `spring.gorm` whose `backend` is clickhouse. Entries naming another backend are left to their own
starter. Zero entries → the starter
registers nothing (`starter_test.go:TestClickhouseNotTriggered`).

---

## 1. Complete worked project

A service with a direct-dial instance and a discovery-backed instance, both against a
single-node ClickHouse. File tree (mirrors [examples/load/](examples/load/)):

```
demo/
├── go.mod
├── main.go
├── discovery.go
├── conf/
│   └── app.properties
├── docker-compose.yml   # from examples/load/docker-compose.yml (clickhouse-server:24)
└── check.sh             # from examples/load/check.sh
```

**go.mod** (deps that matter):

```
require (
    go-spring.org/spring               v1.3.x
    go-spring.org/starter-gorm-clickhouse latest
    gorm.io/gorm                       v1.31.x
)
```

**main.go** (trimmed from `examples/basic/main.go`) — note the ClickHouse-specific modeling:

```go
package main

import (
    "flag"
    "net/http"
    "syscall"
    "time"

    "go-spring.org/spring/gs"
    "go-spring.org/starter-gorm"
    _ "go-spring.org/starter-gorm-clickhouse"
)

// ClickHouse does NOT enforce unique indexes like an OLTP engine — no
// `uniqueIndex` here. An explicit engine is required for AutoMigrate.
type KV struct {
    ID    uint64 `gorm:"primaryKey"`
    Key   string `gorm:"column:kkey"`
    Value string `gorm:"column:vvalue"`
}
func (KV) TableName() string { return "kv" }

type Service struct {
    DB          *gormcore.DB `autowire:"primary"`
    DiscoveryDB *gormcore.DB `autowire:"discovery"`
}

var manual = flag.Bool("manual", false, "keep the server up")

func main() {
    flag.Parse()
    svrBean := gs.Provide(&Service{}).As[gs.Rooter]()
    http.HandleFunc("/clickhouse_version", func(w http.ResponseWriter, r *http.Request) {
        s := svrBean.Interface().(*Service)
        var version string
        if err := s.DB.Raw("SELECT version()").Scan(&version).Error; err != nil {
            _, _ = w.Write([]byte(err.Error()))
            return
        }
        _, _ = w.Write([]byte(version))
    })
    if !*manual {
        go func() {
            time.Sleep(500 * time.Millisecond)
            runTest(svrBean.Interface().(*Service))
        }()
    }
    gs.Run()
}

func runTest(s *Service) {
    // AutoMigrate needs an engine: MergeTree + ORDER BY via table options.
    _ = s.DB.Set("gorm:table_options", "ENGINE=MergeTree ORDER BY (id)").AutoMigrate(&KV{})
    _ = s.DB.Create(&KV{ID: 1, Key: "key", Value: "value"}).Error
    // No multi-statement transactions in ClickHouse — batch insert + Count
    // instead of s.DB.Transaction(...), as the examples/load/ demonstrates.
    batch := []KV{{ID: 2, Key: "k2", Value: "v2"}, {ID: 3, Key: "k3", Value: "v3"}}
    _ = s.DB.Create(&batch).Error
    var discVersion string
    _ = s.DiscoveryDB.Raw("SELECT version()").Scan(&discVersion).Error // proves discovery
    syscall.Kill(syscall.Getpid(), syscall.SIGTERM)
}
```

**discovery.go** — registers the backend the `discovery` instance resolves against:

```go
package main

import "go-spring.org/cloud/discovery"

func init() {
    gs.Provide(func() (discovery.Discovery, error) {
        return discovery.NewStaticDiscovery(    discovery.Endpoint{Addr: "127.0.0.1:9000", Healthy: true}), nil
    }).Name("default")
}
```

**conf/app.properties** (copied from `examples/load/conf/app.properties`):

```properties
spring.gorm.primary.backend=clickhouse
spring.gorm.primary.user=default
spring.gorm.primary.password=
spring.gorm.primary.addr=127.0.0.1:9000        # native protocol port
spring.gorm.primary.db=default
spring.gorm.primary.max-open-conns=10
spring.gorm.primary.max-idle-conns=5
spring.gorm.primary.conn-max-lifetime=30m
spring.gorm.primary.conn-max-idle-time=5m
spring.gorm.primary.ping-timeout=1500ms
spring.gorm.primary.slow-threshold=200ms
# TLS (off here; smoke server is plaintext). To enable a secure native connection:
# spring.gorm.primary.tls.enabled=true
# spring.gorm.primary.tls.insecure-skip-verify=false
# spring.gorm.primary.tls.ca-file=/path/ca.pem
# spring.gorm.primary.tls.cert-file=/path/client-cert.pem   # mTLS supported
# spring.gorm.primary.tls.key-file=/path/client-key.pem

# Discovery instance: no addr — service-name routes, the address comes from the
# discovery backend (an addr set here would be ignored, with a warning).
spring.gorm.discovery.backend=clickhouse
spring.gorm.discovery.user=default
spring.gorm.discovery.password=
spring.gorm.discovery.db=default
spring.gorm.discovery.service-name=clickhouse-cluster
```

**docker-compose.yml** — ClickHouse 24 with both ports and a healthcheck:

```yaml
services:
  clickhouse:
    image: clickhouse/clickhouse-server:24
    ports: ["127.0.0.1:9000:9000", "127.0.0.1:8123:8123"]
    ulimits: { nofile: { soft: 262144, hard: 262144 } }
    healthcheck:
      test: ["CMD-SHELL", "wget --spider -q localhost:8123/ping || exit 1"]
      interval: 3s
      retries: 60
```

**Verify**:

```bash
docker compose up -d && wait-healthy     # or just ./check.sh
go run .                                  # prints "gorm-clickhouse: ..." and "discovery: clickhouse resolved via backend -> ..."
go run . -manual & curl http://127.0.0.1:9090/clickhouse_version
```

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-gorm-clickhouse
  └─ init(): gs.Module(gs.OnProperty("spring.gorm"), ...)   — registration in starter.go
gs.Run()
  ├─ conf.BindByBackend binds the entries whose backend is this dialect, one Config per <entry>
  ├─ build()                                        — starter.go:61-131
  │    ├─ guard: addr or service-name must be set (fail fast)
  │    ├─ useDiscovery = service-name != "" && !mesh.Enabled()
  │    ├─ useNative = useDiscovery || TLS.Enabled
  │    │    native: ch.Options{Addr, Auth, Dial/ReadTimeout}
  │    │      + opts.TLS = security.BuildClient()          (when TLS on)
  │    │      + seed = first live endpoint; Addr = [seed]  (when discovery)
  │    │      + DialContext carries the round's connect budget only
  │    │      + OpenEndpoint(addr): Options copy with Addr=[addr] → ch.OpenDB
  │    │      → clickhouse.New(Config{Conn: ch.OpenDB(opts)})
  │    └─ plain path: clickhouse.Open(DSN)           (no TLS, no discovery)
  ├─ DefaultDriver.CreateClient (selected by ${driver}): gorm.Open → applyPoolSQL (pool knobs) → observe
  │      plugin (db.system=clickhouse) + resilience callbacks (resource
  │      "gorm:clickhouse" + service-name/addr) → *DB bean, named <entry>
  ├─ if ping: startup probe: gormcore.HealthCheck (bounded by ping-timeout)
  └─ SIGTERM → DB.Destroy(): executor → closers → close every endpoint pool
```

Why two paths (source comment, starter.go:73-76): the URL-style DSN can express neither a
custom `*tls.Config` nor a discovery-backed dialer — so either forces the native
`ch.OpenDB` construction; otherwise the plain DSN path stays.

### 2.2 Discovery addressing — one pool per endpoint

`database/sql` decides by itself which physical connection a statement uses, so a single
pool cannot honour a per-round address. With `service-name` set, `build` resolves the
first live endpoint as the SEED, opens gorm over it without connecting at construction
(gorm's automatic ping is disabled and the driver's `SELECT version()` probe is skipped),
and hands gormcore an `OpenEndpoint(addr)` opener: an `Options` copy
with `Addr = [addr]` fed to `ch.OpenDB`. The governance executor picks a peer for every
round and the routing `gorm.ConnPool` executes the statement on that peer's own `*sql.DB`
— a retry re-picks, a republished endpoint set is followed, and departed pools are
reclaimed. `ch.Options.DialContext` no longer selects anything; it only carries the
round's connect budget onto the dial.

With `service-name` set, the configured `addr` is never dialed — `build` requires a
non-empty `addr` **or** `service-name`, and an `addr` left alongside a routing
`service-name` is ignored with a warning (the family-wide rule, `discovery.Addressing`), so
the examples/discovery/'s discovery instance sets none. In mesh mode the configured Addr is used as-is
(sidecar owns discovery+LB), though TLS may still force the native path.

### 2.3 One query, layer by layer

`db.WithContext(ctx).Raw("SELECT version()").Scan(&v)`:

1. the observe plugin's before-callback runs on the statement's context and DECLARES the
   operation (name, `db.system=clickhouse`, `db.operation`, SQL).
2. the `gorm:raw` processor — replaced by gormcore's executor wrapper (governance center:
   timeout/retry/breaker, fault injector when armed; `gorm.ErrRecordNotFound` = success) —
   reads the declared operation off the ctx.
3. the original processor: the routing ConnPool selects the round's endpoint pool →
   native protocol handshake (TLS if `opts.TLS` set) → query.
4. the resilience layer EMITS the signals from the declared operation: the call span
   (db.system=clickhouse), call-level `db.client.operation.duration`, attempt-level
   `db.client.attempt.duration`, `db.client.active_requests`, and the one access log.

---

## 3. Per-key behavior reference

Keys under `spring.gorm.<name>.*`. Common keys (10) and wrapper `observability`:
[gormcore](../starter-gorm/USAGE.md#2-configuration-reference).

### 3.1 Connection keys (config.go:31-45)

| Key | Type | Default | Behavior / coupling | Misconfiguration consequence |
|-----|------|---------|---------------------|------------------------------|
| `addr` | string | "" | host:port of the **native** protocol (typically 9000 — not the HTTP 8123 port). ⚠ One of `addr`/`service-name` mandatory (build guard). | HTTP port → handshake garbage / connection failure on the first query (or the startup probe with `ping=true`). Both empty → "one of addr or service-name must be set". |
| `user` | string | "default" | DSN userinfo / `ch.Auth.Username`. | Wrong user → auth error on the first query (or the startup probe with `ping=true`). |
| `password` | string | "" | DSN userinfo / `ch.Auth.Password`. | — |
| `db` | string | "default" | DSN path / `ch.Auth.Database`. | Unknown db → connection failure on the first query (or the startup probe with `ping=true`). |
| `dial-timeout` | duration | 0 | DSN `dial_timeout=2s` (Go duration string, not truncated) / `ch.Options.DialTimeout`. | Too low → dial timeouts on cold clusters. |
| `read-timeout` | duration | 0 | DSN `read_timeout=30s` / `ch.Options.ReadTimeout`. ⚠ Long analytical queries need this generous or unset. | Too low → big SELECTs aborted mid-read. |

### 3.2 TLS block (`tls.*`, shared security.TLSConfig at config.go:45)

Unlike sqlserver (DSN params), ClickHouse TLS is a real `*tls.Config`: enabling it **switches
the starter to the native driver path** (`useNative`, starter.go:78) and sets
`opts.TLS = c.TLS.BuildClient()` — **no `secure_connection` / `https` DSN parameter is ever
emitted**. All six keys are live here:

| Key | Default | Behavior |
|-----|---------|----------|
| `tls.enabled` | false | On → native path + `opts.TLS`. An unreadable `ca-file` fails the build *before* any dial (starter_test.go pins this). |
| `tls.ca-file` | "" | Root CA bundle for server verification (`RootCAs`). |
| `tls.cert-file` + `tls.key-file` | "" | Client key pair — **mTLS is expressible** for this dialect (security `Build()` loads both). |
| `tls.server-name` | "" | Overrides the name checked against the server cert — useful when dialing by IP. |
| `tls.insecure-skip-verify` | false | Dev-only escape hatch. |

### 3.3 Discovery keys (from Common)

`service-name` (activates the resolver dialer), `scheme`, `discovery` (backend bean name; required for discovery routing). ⚠ With `service-name` set, `addr` is unused — the
seed endpoint resolves `opts.Addr`; an `addr` set anyway is ignored with a warning.

### 3.4 Dialect gotchas (ClickHouse is OLAP)

- No multi-statement transactions — `db.Transaction(...)` is not the tool; batch writes +
  async engine semantics are ([docs](https://clickhouse.com/docs)).
- No unique-index enforcement; `uniqueIndex` tags are decorative (examples/load/ omits them).
- `AutoMigrate` needs an engine: pass `gorm:table_options` (e.g. `ENGINE=MergeTree
  ORDER BY (id)`), as the examples/load/ does.

---

## 4. Verification & fault drills

### 4.1 Drill: TLS on/off

1. Baseline: run §1 as-is (plaintext 9000) — round trip OK.
2. Enable TLS without a TLS-enabled server:

```properties
spring.gorm.primary.tls.enabled=true
```

3. `go run .` → the native-path handshake hangs/fails on the **first query** (with
   `ping=true` the startup probe fails within `ping-timeout`) — proving TLS took effect
   (native path) rather than silently no-op'ing.
4. Against a TLS-enabled server (`docker run ... clickhouse/clickhouse-server:24` with
   `clickhouse-server-config` TLS, port 9440): set `addr=<host>:9440`, `tls.enabled=true`,
   plus `tls.ca-file`/`tls.server-name`; round trip returns. Add `cert-file`+`key-file` to
   require mTLS (all six keys live on this dialect).
5. Flip `tls.enabled=false` + `addr` back — plain DSN path reconnects (this also exercises
   the dual-path switch, §2.1).

### 4.2 Verify discovery addressing

The examples/discovery/'s `discovery` instance sets no `addr` — the seed endpoint fills `opts.Addr`;
`Response from discovered server:` proves the address came from the backend. Scale the backend endpoint and watch new
subsequent governed rounds land on it — every round picks a peer and runs on that endpoint's pool.

### 4.3 Resilience / fault drill (examples/governance/source.go)

```bash
cd examples/governance/source.go && docker compose up -d
go run . -duration=10s                        # baseline SELECT 1
# set fire (hot-reload via the policy roots):
#   spring.fault.client.rate=0.5  spring.fault.client.error=generic
go run . -duration=10s                        # ~50% injected in the breakdown
```

The op stays a pure read round trip on purpose — ClickHouse's column-store schema model
makes per-iteration inserts/migrations brittle (examples/governance/source.go comment).

### 4.4 Observability (example-otel)

Run `example-otel` (Jaeger via compose): per-query spans `db.system=clickhouse` with the
SQL statement, call-level `db.client.operation.duration` and attempt-level
`db.client.attempt.duration` plus `db.client.active_requests` on :9464/metrics, access log
by `observability` level.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|------|--------------|------|
| Startup fails: "one of addr or service-name must be set" | both empty | set one (build guard, starter.go:62-64). |
| Handshake garbage / immediate query failure | `addr` points at HTTP port 8123, not native 9000 | use the native port. |
| Connection fails right after enabling TLS (startup probe with `ping=true`, first query otherwise) | server not TLS-enabled on that port | §4.1: use 9440 + tls keys, or disable. |
| Big analytical queries abort mid-read | `read-timeout` too low | raise or leave 0. |
| `AutoMigrate` fails (missing ENGINE) | ClickHouse requires a table engine | `Set("gorm:table_options", "ENGINE=MergeTree ORDER BY (id)")`. |
| Transaction code errors / no effect | ClickHouse has no multi-statement tx | batch writes; see dialect gotchas §3.4. |
| Duplicate rows despite uniqueIndex tag | uniqueIndex not enforced by ClickHouse | dedupe at write/model level. |
| Discovery instance never connects | backend label mismatch / service unregistered | check the bean name vs the `discovery` key. |
| TLS works but cert hostname mismatch | dialing by IP | set `tls.server-name` (live on this dialect). |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Dialect-specific keys | 6 conn + 6 tls = 12 (+10 Common, +1 wrapper) |
| Required | 0 hard (addr-or-service-name guarded at build) |
| Quickstart external deps | 1 (ClickHouse, docker) |
| Dead bound keys | 0 |
| "Watch out" entries | 5 |

Design suspects: dual construction paths (DSN vs native) mean TLS/discovery behavior
diverges from the DSN-only dialects — invisible in config; `read-timeout` semantics differ per
path (DSN string vs `ch.Options`) though both come from the same key. (Closed 2026-12-17:
"dummy `addr` still populates `opts.Addr` on the discovery path" — the seed endpoint does,
so the examples/discovery/'s discovery instance sets no `addr`.)
