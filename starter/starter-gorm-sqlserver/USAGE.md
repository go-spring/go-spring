# starter-gorm-sqlserver Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `config.go`, `starter_test.go`) and the runnable
examples: [examples/load/](examples/load/), [examples/governance/source.go](examples/governance/source.go), [example-otel/](example-otel/)
(docker-gated `check.sh`). **SQL Server connection semantics are the driver's** —
[microsoft/go-mssqldb](https://github.com/microsoft/go-mssqldb) (via
[gorm.io/driver/sqlserver](https://gorm.io/docs/connecting_to_the_database#SQL-Server));
GORM semantics are [gorm's](https://gorm.io/docs/). Shared wrapper lifecycle, pool/observe/
health wiring and per-instance Driver wiring live in [gormcore](../starter-gorm/USAGE.md) and are
not repeated here.

**Activation**: one `*gormcore.DB` bean named `<entry>` (plus a paired `health.Indicator`) per entry
under `spring.gorm` whose `backend` is sqlserver. Entries naming another backend are left to their own
starter. Zero entries → the starter registers
nothing (`starter_test.go:TestSqlserverNotTriggered`).

---

## 1. Complete worked project

A service with a direct-dial instance, plus a discovery-backed instance whose address comes
from a registered discovery backend. File tree (mirrors [examples/load/](examples/load/)):

```
demo/
├── go.mod
├── main.go
├── discovery.go
├── conf/
│   └── app.properties
├── docker-compose.yml   # from examples/load/docker-compose.yml
└── check.sh             # from examples/load/check.sh
```

**go.mod** (deps that matter):

```
require (
    go-spring.org/spring             v1.3.x
    go-spring.org/starter-gorm-sqlserver latest
    gorm.io/gorm                     v1.31.x
)
```

**main.go** (trimmed from `examples/basic/main.go`):

```go
package main

import (
    "flag"
    "net/http"
    "os"
    "syscall"
    "time"

    "go-spring.org/spring/gs"
    "go-spring.org/starter-gorm"
    _ "go-spring.org/starter-gorm-sqlserver"
    "gorm.io/gorm"
)

// `key`/`value` are reserved words in SQL Server — remap the columns.
type KV struct {
    ID    uint   `gorm:"primaryKey"`
    Key   string `gorm:"column:kkey;size:64;uniqueIndex"`
    Value string `gorm:"column:vvalue;size:255"`
}

type Service struct {
    DB          *gormcore.DB `autowire:"primary"`
    DiscoveryDB *gormcore.DB `autowire:"discovery"`
}

var manual = flag.Bool("manual", false, "keep the server up")

func main() {
    flag.Parse()
    svrBean := gs.Provide(&Service{}).As[gs.Rooter]()
    http.HandleFunc("/sqlserver_version", func(w http.ResponseWriter, r *http.Request) {
        s := svrBean.Interface().(*Service)
        var version string
        if err := s.DB.Raw("SELECT @@VERSION").Scan(&version).Error; err != nil {
            _, _ = w.Write([]byte(err.Error()))
            return
        }
        _, _ = w.Write([]byte(version))
    })
    if !*manual {
        go func() {
            time.Sleep(500 * time.Millisecond)
            runTest(svrBean.Interface().(*Service))  // migrate/CRUD/tx + discovery round trip
        }()
    }
    gs.Run()
}
```

**discovery.go** — registers the discovery backend the `discovery` instance resolves
against (in a real deployment this is your company's adapter):

```go
package main

import "go-spring.org/cloud/discovery"

func init() {
    gs.Provide(func() (discovery.Discovery, error) {
        return discovery.NewStaticDiscovery(    discovery.Endpoint{Addr: "127.0.0.1:1433", Healthy: true}), nil
    }).Name("default")
}
```

**conf/app.properties** (copied from `examples/load/conf/app.properties`):

```properties
spring.gorm.primary.backend=sqlserver
spring.gorm.primary.user=sa
spring.gorm.primary.password=Str0ng!Passw0rd
spring.gorm.primary.host=127.0.0.1
spring.gorm.primary.port=1433
spring.gorm.primary.db=master
# pool / ping / slow log
spring.gorm.primary.dial-timeout=5s
spring.gorm.primary.connect-timeout=10s
spring.gorm.primary.max-open-conns=10
spring.gorm.primary.max-idle-conns=5
spring.gorm.primary.conn-max-lifetime=30m
spring.gorm.primary.conn-max-idle-time=5m
spring.gorm.primary.ping-timeout=1500ms
spring.gorm.primary.slow-threshold=200ms
# TLS (off here). To enable encryption:
# spring.gorm.primary.tls.enabled=true
# spring.gorm.primary.tls.insecure-skip-verify=true
# spring.gorm.primary.tls.ca-file=/path/server-cert.pem

# Discovery instance: no host/port — service-name routes, the address comes
# from the discovery backend (a host set here would be ignored, with a warning).
spring.gorm.discovery.backend=sqlserver
spring.gorm.discovery.user=sa
spring.gorm.discovery.password=Str0ng!Passw0rd
spring.gorm.discovery.db=master
spring.gorm.discovery.service-name=sqlserver-cluster
```

**docker-compose.yml** — SQL Server 2022 with a healthcheck (startup is slow; the port
opens well before the server can serve queries):

```yaml
services:
  sqlserver:
    image: mcr.microsoft.com/mssql/server:2022-latest
    ports: ["127.0.0.1:1433:1433"]
    environment: { ACCEPT_EULA: "Y", MSSQL_SA_PASSWORD: "Str0ng!Passw0rd" }
    healthcheck:
      test: ["CMD-SHELL", >-
        /opt/mssql-tools18/bin/sqlcmd -S localhost -U sa -P "Str0ng!Passw0rd" -No -Q "SELECT 1"
        || /opt/mssql-tools/bin/sqlcmd -S localhost -U sa -P "Str0ng!Passw0rd" -Q "SELECT 1"]
      interval: 5s
      retries: 40
      start_period: 30s
```

**Verify**:

```bash
docker compose up -d && wait-healthy     # or just run ./check.sh (does all of it)
go run .                                  # prints "gorm-sqlserver: ..." and "discovery: sqlserver resolved via backend -> version OK"
go run . -manual &                        # then:
curl http://127.0.0.1:9090/sqlserver_version
```

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-gorm-sqlserver
  └─ init(): gs.Module(gs.OnProperty("spring.gorm"), ...)   — registration in starter.go
gs.Run()
  ├─ conf.BindByBackend binds the entries whose backend is this dialect, one Config per <entry>
  ├─ build()                                        — starter.go:63-107
  │    ├─ guard: host or service-name must be set (fail fast)
  │    ├─ c.NewResolver(ctx)                        — nil when no service-name or mesh on
  │    ├─ discovery path: seed = first live endpoint; msdsn.Parse(DSN over the seed)
  │    │    → mssql.NewConnectorConfig; Dialer only carries the round's connect budget
  │    │    → sqlserver.New(Config{Conn: sql.OpenDB(connector)})
  │    │    → OpenEndpoint(addr): msdsn.Config copy, Host/Port swapped, new connector + sql.OpenDB
  │    └─ plain path: sqlserver.Open(DSN)
  ├─ DefaultDriver.CreateClient (selected by ${driver}): gorm.Open → applyPoolSQL (pool knobs) → observe
  │      plugin (db.system=microsoft.sql_server) + resilience callbacks (resource
  │      "gorm:sqlserver" + service-name/host) → *DB bean, named <entry>
  ├─ if ping: startup probe: gormcore.HealthCheck (bounded by ping-timeout)
  ├─ run; every governed round routes to the picked endpoint's own pool
  └─ SIGTERM → DB.Destroy(): executor → closers → close every endpoint pool
```

### 2.2 Discovery addressing — one pool per endpoint

`database/sql` decides by itself which physical connection a statement uses, so a single
pool cannot honour a per-round address. With `service-name` set, `build` resolves the first
live endpoint as the SEED, opens gorm over it, and hands gormcore an `OpenEndpoint(addr)`
opener: an `msdsn.Config` copy with `Host`/`Port` swapped, fed to
`mssql.NewConnectorConfig` + `sql.OpenDB`. The governance executor picks a peer per round
and the routing `gorm.ConnPool` executes on that peer's own `*sql.DB` — a retry re-picks, a
republished endpoint set is followed, departed pools are reclaimed. The Connector's
`Dialer` no longer selects anything; it only carries the round's connect budget.

Consequence: with `service-name` set, the configured `host`/`port` are never dialed — but
they are **not optional either**: the seed DSN must parse through `msdsn.Parse`. The
examples/discovery/ sets deliberate dummies `0.0.0.0`/`0` to prove addressing comes from discovery. In
mesh mode (`Runtime.UsesDiscovery` returns false) the configured Host is used as-is — the
sidecar owns discovery+LB.

### 2.3 One query, layer by layer

`db.WithContext(ctx).Raw("SELECT @@VERSION").Scan(&v)`:

1. the observe plugin's `before_raw`-anchored callback runs on the statement's context and
   DECLARES the operation (name, `db.system=microsoft.sql_server`, `db.operation`, SQL).
2. the `gorm:raw` processor — replaced by gormcore's executor wrapper (governance center:
   timeout/retry/breaker, fault injector when armed; `gorm.ErrRecordNotFound` = success) —
   reads the declared operation off the ctx.
3. the original processor: the routing ConnPool selects the round's endpoint pool →
   TDS login (encrypt per DSN, §3.2) → query.
4. the resilience layer EMITS the signals from the declared operation: the call span
   (db.system=microsoft.sql_server), call-level `db.client.operation.duration`,
   attempt-level `db.client.attempt.duration`, `db.client.active_requests`, and the one
   access log.

---

## 3. Per-key behavior reference

Keys under `spring.gorm.<name>.*`. Common keys (10) and wrapper `observability`:
[gormcore](../starter-gorm/USAGE.md#2-configuration-reference).

### 3.1 Connection keys (config.go:32-45)

| Key | Type | Default | Behavior / coupling | Misconfiguration consequence |
|-----|------|---------|---------------------|------------------------------|
| `user` / `password` | string | — **required** (no default in tag) | Query-escaped into the DSN userinfo. | Missing → bind error at startup. |
| `host` | string | "" | Dialed when no `service-name`. ⚠ One of `host`/`service-name` is mandatory (build guard, starter.go:64-66). | Both empty → instance fails fast with "one of host or service-name must be set". |
| `port` | string | 1433 | String, appended after `:`. | Wrong port → connection failure on the first query (or the startup probe with `ping=true`, bounded by `ping-timeout`). |
| `db` | string | — **required** | DSN `database=` parameter. | Missing → bind error. |
| `dial-timeout` | duration | 0 | → DSN `dial+timeout=<seconds>` (integer seconds; sub-second values **round up** to 1s — truncation to 0 would mean "no timeout"). 0 = driver default. | Too low → intermittent dial timeouts on loaded networks. |
| `connect-timeout` | duration | 0 | → DSN `connection+timeout=<seconds>` (same round-up rule). 0 = driver default. SQL Server has no DSN read/write timeout — per-op deadlines go through `WithContext` + governance. | Too low → login timeouts under load. |

### 3.2 TLS block (`tls.*`, a SQL Server-local subset — config.go)

The mapping is onto **DSN parameters**, not a `*tls.Config`. Only the keys the DSN can
express are bound; the wider shared security block's `cert-file`/`key-file` have no DSN slot
here, so binding them would advertise dead configuration and they were **removed** (2026-08):

| Key | Default | Maps to | Note |
|-----|---------|---------|------|
| `tls.enabled` | false | `encrypt=true` | Off → no `encrypt` param emitted; the go-mssqldb default applies (see [its docs](https://github.com/microsoft/go-mssqldb#connection-parameters)). |
| `tls.insecure-skip-verify` | false | `TrustServerCertificate=true` | Only emitted when `encrypt=true` (nested under Enabled, config.go:103-105). |
| `tls.ca-file` | "" | `certificate=<url-escaped path>` | A PEM server certificate path; verified by `starter_test.go` (`certificate=%2Fca.pem`). |
| `tls.server-name` | "" | `hostNameInCertificate=<url-escaped name>` | The name checked against the server certificate (`tls.Config.ServerName`). Set it when dialing by IP or through a discovery label, where the resolved address is not the name in the certificate. |
Removed keys: `tls.cert-file`, `tls.key-file` — the sqlserver Config binds its own four-field TLS block (enabled / insecure-skip-verify / ca-file / server-name). Setting them now fails with an unknown-key error. mTLS remains inexpressible through the DSN — use a custom connector if needed.

### 3.3 Discovery keys (from Common)

`service-name` (activates the resolver dialer), `scheme`, `discovery` (backend bean name; required for discovery routing) — see gormcore. ⚠ When `service-name` is set, keep `host`/`port` at
parseable dummies; they are ignored but still embedded in the DSN that `msdsn.Parse`
validates.

---

## 4. Verification & fault drills

### 4.1 Drill: TLS handshake failure (encrypt against a plaintext/untrusted server)

1. Start the compose SQL Server (its self-signed cert is untrusted by your host).
2. Enable encryption without trusting it:

```properties
spring.gorm.primary.tls.enabled=true
```

3. `go run .` → the first query fails with a TLS trust error (with `ping=true` the startup probe fails within `ping-timeout`)
   (certificate signed by unknown authority).
4. Add trust (either fixes it):

```properties
spring.gorm.primary.tls.insecure-skip-verify=true   # dev only
# or: tls.ca-file=/path/to/server-cert.pem
```

5. Flip `tls.enabled=false` again — plain TDS reconnects. This drills both directions of
   the encrypt mapping.

### 4.2 Verify discovery addressing

The examples/discovery/'s `discovery` instance sets no `host`/`port` — the seed endpoint fills them; a successful
`Response from discovered server:` line proves the dialed address came from the backend.
With a live backend, scale the service and watch new pool connections land on the new
endpoint — every governed round picks a peer and runs on that endpoint's pool.

### 4.3 Resilience / fault drill (examples/governance/source.go)

```bash
cd examples/governance/source.go && docker compose up -d
go run . -duration=10s                       # baseline SELECT 1 throughput
# set fire — edit conf/{timeoutretry,breaker,ratelimit}.properties (hot-reload via the policy roots's file source):
#   spring.fault.client.rate=0.5  spring.fault.client.error=generic
go run . -duration=10s                       # error breakdown shows ~50% injected
```

The breaker (`spring.governance.client.resilience.error-threshold=20`) trips visible in the same breakdown;
`WithContext` threads the harness deadline so the 500 ms timeout can interrupt in-flight
queries.

### 4.4 Observability (example-otel)

Run `example-otel` (Jaeger via its compose): per-query spans `db.system=microsoft.sql_server`
with the SQL statement, call-level `db.client.operation.duration` and attempt-level
`db.client.attempt.duration` plus `db.client.active_requests` on :9464/metrics, access log by
`observability` level. `slow-threshold=200ms` additionally swaps in gorm's slow-query
logger (routed through go-spring.org/log, TagAppDef, plain-text body).

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Startup fails: "one of host or service-name must be set" | both empty | set one (build guard, starter.go:64-66). |
| Startup ping timeout against a healthy host | server still initializing (mssql image is slow) | rely on the compose healthcheck, not the open port. |
| TLS trust error on the startup probe (`ping=true`) or first query | `tls.enabled=true` without `insecure-skip-verify`/`ca-file` | add trust or disable encrypt (§4.1). |
| Expecting mTLS, client never presents a cert | `tls.cert-file`/`key-file` are not bound | not expressible via the DSN; needs a custom connector. |
| Cert hostname mismatch with discovery dummies | the discovery-resolved address is not the name in the certificate | set `tls.server-name` to the certificate's name (→ `hostNameInCertificate`). |
| Discovery instance never connects | backend label mismatch (`discovery` key) or service not registered | check the bean name vs config; resolver errors log at startup. |
| Login timeouts under load | `connect-timeout` too low | raise, or leave 0 for the driver default. |
| `key`/`value` column SQL errors | reserved words in SQL Server | remap via gorm tags (`column:kkey`), as the examples/load/ does. |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Dialect-specific keys | 7 conn + 4 tls = 11 (+10 Common, +1 wrapper) |
| Required | 3 (`user`, `password`, `db`) + host-or-service-name |
| Quickstart external deps | 1 (SQL Server, docker) |
| Dead bound keys | 0 (unbound security keys removed 2026-08; server-name re-bound 2026-09) |
| "Watch out" entries | 5 |

Design suspects: no path to a `*tls.Config`-based connector for mTLS (the
shared-block-vs-dialect mismatch and the sub-second truncation were fixed 2026-08); the
"dummy host/port still required for DSN parsing" suspect was closed 2026-12-17 — the discovery
arm fills host/port from the seed endpoint before parsing, so the examples/load/ sets none.
