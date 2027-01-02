# starter-gorm-postgresql Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). Anchored to [examples/basic/](examples/basic/),
[examples/discovery/](examples/discovery/), [examples/governance/](examples/governance/),
[examples/observability/](examples/observability/), [examples/load/](examples/load/) and
[examples/driver/](examples/driver/). **GORM semantics are [gorm's](https://gorm.io/docs/);
PostgreSQL connection-string semantics are [pgx's](https://github.com/jackc/pgx/blob/master/connstring.go)
(libpq-compatible, incl. `sslmode`)** — this doc covers the binding surface and the go-spring increment
(wiring, discovery, TLS, observe, health).

**Activation**: one client bean (named `<name>`) per `spring.gorm.<name>` entry
(`OnProperty` prefix check on `spring.gorm`). The entry's `backend` names this dialect; entries
naming another backend are left to their own starter. No `enabled` key. Shared lifecycle (wrapper, pool, observe plugin, health,
per-instance Driver wiring, and the per-key `Common` table) is documented in
[starter-gorm's USAGE](../starter-gorm/USAGE.md) and not repeated here.

---

## 1. Complete worked project

A service with a fixed-host `primary` instance, actuator health and OTel observability. File tree:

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
    go-spring.org/spring                 v1.3.4
    go-spring.org/starter-gorm-postgresql  latest
    go-spring.org/starter-actuator       latest   // /health + /readyz
    go-spring.org/starter-otel           latest   // trace/metric export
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
    _ "go-spring.org/starter-gorm-postgresql"
)

func main() {
    gs.Provide(dao.NewService).As[gs.Rooter]()
    gs.Run()
}
```

**dao/dao.go** — inject by instance name:

```go
package dao

import (
    "go-spring.org/starter-gorm"
    _ "go-spring.org/starter-gorm-postgresql"
)

type Service struct {
    DB *gormcore.DB `autowire:"primary"`
}

func NewService() *Service { return &Service{} }

func (s *Service) Init() error { // gs InitMethod: table + smoke query
    if err := s.DB.AutoMigrate(&KV{}); err != nil {
        return err
    }
    return s.DB.Exec("SELECT 1").Error
}
```

**conf/app.properties** — the complete, commented surface:

```properties
# --- primary: fixed host ------------------------------------------------------
spring.gorm.primary.backend=postgresql
spring.gorm.primary.host=127.0.0.1
spring.gorm.primary.port=5432
spring.gorm.primary.user=postgres
spring.gorm.primary.password=123456
spring.gorm.primary.db=test
spring.gorm.primary.sslmode=disable      # smoke DB is plaintext
spring.gorm.primary.max-open-conns=10
spring.gorm.primary.max-idle-conns=5
spring.gorm.primary.conn-max-lifetime=30m
spring.gorm.primary.slow-threshold=200ms
# TLS via sslmode + cert material (commented; see §3):
# spring.gorm.primary.sslmode=verify-full
# spring.gorm.primary.sslrootcert=/path/ca.pem
# spring.gorm.primary.sslcert=/path/client-cert.pem
# spring.gorm.primary.sslkey=/path/client-key.pem
# Or use the mysql-symmetric tls.* block (one certificate key set; sslmode must not be disable):
# spring.gorm.primary.tls.enabled=true
# spring.gorm.primary.tls.ca-file=/path/ca.pem

# --- actuator (aggregates gorm:postgresql:<name> indicators) ---------------------
spring.actuator.addr=:9370

# --- observability --------------------------------------------------------------
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=9464
```

**Bring up and verify**:

```bash
docker run -d --name postgres -p 127.0.0.1:5432:5432 \
  -e POSTGRES_PASSWORD=123456 -e POSTGRES_DB=test postgres:16
# Jaeger all-in-one for traces (optional):
docker run -d --name jaeger -p 127.0.0.1:16686:16686 -p 127.0.0.1:4317:4317 jaegertracing/all-in-one:1.76.0
go run .

curl -i 127.0.0.1:9370/readyz                 # UP: gorm:postgresql:primary
curl -i 127.0.0.1:9370/health
curl -s 127.0.0.1:9464/metrics | grep db_client_operation_duration
curl -s '127.0.0.1:16686/api/traces?service=demo&limit=1' | grep '"data":\['
```

---

## 2. Assembly & timing

```
import starter-gorm-postgresql
  └─ init: gs.Module(gs.OnProperty("spring.gorm"), ...)   — registration in starter.go
gs.Run()
  ├─ OnProperty("spring.gorm") fires; conf.BindByBackend binds the entries whose backend is this dialect, one Config per <name>,
  │    then Config.Validate runs (host or service-name must be set; tls.enabled conflicts with sslmode=disable;
  │    tls.* certificate keys must not be mixed with sslrootcert/sslcert/sslkey)
  ├─ per instance: newClient (injects *outbound.Runtime; picks Driver by ${driver}) → DefaultDriver.CreateClient:
  │    build(ctx, c, runtime)
  │    ├─ DSN(): "host=.. port=.. user=.. password=.. dbname=.. sslmode=.." (+ optional parts)
  │    ├─ discovery (service-name set, mesh off): Common.NewPickPool calls runtime.DiscoveryResolver
  │    │    and runtime.LoadBalance.Chain(resolver, service) for the governed chain + resolver,
  │    │    resolves the first live endpoint as the SEED and fills the DSN from the seed
  │    │    host/port (configured host/port are replaced)
  │    ├─ pgx.ParseConfig(DSN): validates the DSN/port and reads sslrootcert/sslcert/sslkey when set
  │    ├─ with tls.enabled=true: c.TLS.BuildClient() yields *tls.Config, MERGED into pgxCfg.TLSConfig
  │    │    (overriding only fields the tls block actually configures: RootCAs/Certificates/
  │    │     InsecureSkipVerify/ServerName; an unset ServerName defaults to the endpoint host —
  │    │     host for a direct entry, each endpoint's own host in discovery mode)
  │    └─ discovery: OpenEndpoint(addr) copies pgxCfg, swaps Host/Port (and defaults ServerName per
  │          endpoint when unset) and wraps stdlib.OpenDB; DialFunc only carries the round's budget
  │    gormcore.Open: gorm.Open over the seed -> applyPoolSQL (pool knobs)
  │       -> observe plugin (db.system=postgresql) -> governance: resilience/fault executor callbacks
  │       on service label "gorm:postgresql:<service-name|host>" -> *DB bean
  ├─ if ping: startup probe: gormcore.StartupPing (HealthCheck → Ping, bounded by ping-timeout)
  ├─ Provide *DB .Name(<entry>).Destroy((*DB).Close)
  ├─ when health=true: health indicator "gorm:postgresql:<name>" exported as health.Indicator
  └─ DB.Close (SIGTERM): exec.Close (plus txExec.Close for discovery entries) -> close every endpoint pool
```

**One query, layer by layer** (starter-otel imported):
`db.WithContext(ctx).Exec("SELECT 1")` → the resilience callback wrapping `gorm:raw` calls the
observe plugin's `Plugin.Operation(tx, "raw")` to build the `chain.Operation` (name,
`db.system=postgresql`, `db.operation`, SQL and access tag; the plugin dry-runs the dialect
processor on a session sharing the statement to obtain the SQL) and passes it explicitly to
`chain.Run` (not carried on ctx) → the executor chain built by `runtime.ExecutorFor` runs: the
outbound observe layer at the outermost position EMITS the signals (the call span
(`db.system=postgresql`), the call-level `db.client.operation.duration`, the attempt-level
`db.client.attempt.duration`, `db.client.active_requests`, and one access log record: error → Warn,
plain success → Info, success with SQL → Debug) → the routing ConnPool reads the peer the round
picked and takes a conn from THAT endpoint's own `*sql.DB` (a retry re-picks, so it can land on
another endpoint) → pgx executes.

**Why one pool per endpoint**: `database/sql` decides which physical connection a statement uses
itself, so a single pool cannot honour a per-round address. The starter parses the pgx config once
(over the seed endpoint) and opens one `*sql.DB` per discovered `host:port` from a config copy with
`Host`/`Port` swapped (`stdlib.OpenDB`). In discovery mode the configured `host`/`port` are replaced
by the resolved seed, so they need not be real addresses; gorm opens over the seed without
connecting at construction (automatic ping is disabled, and no version probe runs), so the seed
only has to be reachable when a query actually falls back to its pool.

---

## 3. Per-key behavior reference

PostgreSQL-specific keys under `spring.gorm.<name>.*` (shared keys are in the per-key table of
[starter-gorm USAGE §3](../starter-gorm/USAGE.md)):

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `driver` | string | `""` | Picks the `Driver` bean by name; empty = the default `DefaultDriver`. | Naming a missing bean → construction fails. |
| `host` | string | — | DSN `host=`. Required **unless** `service-name` is set. ⚠ In discovery mode the resolved seed endpoint replaces it (a set host logs a warning). | Neither host nor service-name → binding validation error `one of host or service-name must be set`. |
| `port` | string | `5432` | DSN `port=`. ⚠ In discovery mode the seed endpoint's port replaces it. | Non-numeric port fails the build for a direct entry. |
| `user` | string | — | DSN `user=`. **Required** (expr `$ != ''`). | Empty → bind-time expr failure. |
| `password` | string | "" | DSN `password=`. Optional (no expr). Values with whitespace, quotes or backslashes are quoted and escaped. | Auth failure at first query (or at the startup probe with `ping=true`). |
| `db` | string | — | DSN `dbname=`. **Required** (expr `$ != ''`). | Empty → bind-time expr failure. |
| `sslmode` | string | `disable` | DSN `sslmode=` — decides whether TLS negotiates (libpq values: `disable`/`allow`/`prefer`/`require`/`verify-ca`/`verify-full`; semantics per [pgx/libpq](https://www.postgresql.org/docs/current/libpq-connect.html#LIBPQ-CONNECT-SSLMODE)). With `tls.enabled=true` a `*tls.Config` is merged into pgx's config while `sslmode` still decides negotiation, and `sslmode=disable` is rejected at bind time. | Left at `disable` against a TLS-only server → connection refused; `sslmode=require` without a root cert (and no `tls.ca-file`) → server cert unverified; `tls.enabled` + `sslmode=disable` → bind-time error. |
| `sslrootcert` | string | "" | DSN `sslrootcert=` (PEM CA path). Meaningful for `verify-ca`/`verify-full`. ⚠ Conflicts with `tls.ca-file` when both are set (rejected at bind, regardless of `tls.enabled`). | Unreadable path → build fails in `pgx.ParseConfig`. |
| `sslcert` / `sslkey` | string | "" | DSN `sslcert=` / `sslkey=` (client-cert pair) for mTLS auth. ⚠ Supplying them while `sslmode=disable` does nothing; they conflict with `tls.cert-file`/`tls.key-file` when both are set (rejected at bind, regardless of `tls.enabled`). | Pair set without sslmode bump → silently plaintext; unreadable/half-configured pair → build failure. |
| `timezone` | string | "" | DSN `TimeZone=` (literal capital-T parameter, as the gorm postgres driver expects). Sets the session time zone. | Unset = server default. |
| `connect-timeout` | duration | 0 | DSN `connect_timeout=` in whole **seconds** (rounded **up**: 500ms → 1, 2500ms → 3). | 0 = no explicit bound (OS default). |
| `tls.*` | block | off | 6 shared `security` keys (`enabled`/`ca-file`/`cert-file`/`key-file`/`server-name`/`insecure-skip-verify`). When enabled, `BuildClient()` is MERGED into the `*tls.Config` pgx parsed from `sslmode`: only fields the tls block actually configures override (CA→`RootCAs`, key pair→`Certificates`, `insecure-skip-verify`, `server-name`), keeping the checks pgx derived from `sslmode`. An unset `tls.server-name` defaults to the endpoint host (the configured `host` for a direct entry; each endpoint's own host in discovery mode). ⚠ Cannot be combined with `sslrootcert`/`sslcert`/`sslkey`, and `sslmode` must not be `disable`. | `tls.enabled=true` + `sslmode=disable` → bind-time error; `tls.*` cert keys with `ssl*` cert keys (regardless of `tls.enabled`) → bind-time error; unreadable `ca-file` → build failure. |

Dialect-specific ⚠ couplings: `sslmode` gates `sslrootcert`/`sslcert`/`sslkey` (or use the `tls.*`
cert keys instead); `tls.enabled` + `sslmode=disable` and `tls.*` cert keys mixed with `ssl*` cert
keys → bind-time error; discovery mode kills `host`/`port` dialing (replaced by the seed endpoint).

Config-audit (value tags in this starter): `driver`, `host`, `port`, `user`, `password`, `db`, `sslmode`,
`timezone`, `connect-timeout`, `sslrootcert`, `sslcert`, `sslkey`, `tls` — all and only the table above.

---

## 4. Verification & fault drills

### 4.1 Baseline

```bash
curl -i 127.0.0.1:9370/readyz                       # gorm:postgresql:primary indicator UP
curl -s 127.0.0.1:9464/metrics | grep db_client_operation_duration
```

### 4.2 TLS drill

Pick one of the two forms (one certificate key set only):

```properties
# Path A: sslmode + ssl* cert keys
spring.gorm.primary.sslmode=verify-full
spring.gorm.primary.sslrootcert=/path/ca.pem

# Path B: mysql-symmetric tls.* block (sslmode must not be disable; cannot combine with ssl* keys)
# spring.gorm.primary.sslmode=verify-full
# spring.gorm.primary.tls.enabled=true
# spring.gorm.primary.tls.ca-file=/path/ca.pem
```

1. Pick one form and restart; with `ping=true` the startup probe (`ping-timeout` bound) fails fast
   if negotiation fails, with the default `ping=false` the first query fails. `tls.enabled=true`
   with `sslmode=disable`, or `tls.*` cert keys mixed with `sslrootcert`/`sslcert`/`sslkey`
   (regardless of `tls.enabled`), fails at bind time.
2. Verify server-side: `SELECT ssl, version FROM pg_stat_ssl WHERE pid = pg_backend_pid();`
   returns `ssl | TLSv1.3`.
3. Negative check: flip `sslmode=disable` against a TLS-only server → connection error on the
   startup probe (`ping=true`) or the first query.

### 4.3 Wrong-db drill

Remove `db` → bind-time expr `$ != ''` failure. With a non-empty wrong name the app still starts —
construction does not connect by default (`ping=false`) — then the first query (e.g. `AutoMigrate`
in `Init`) fails with `database "x" does not exist`.

### 4.4 Discovery failover (outline)

Mirror the mysql starter's drill (§4.3 of its USAGE): add an instance with
`service-name=postgres-cluster` + an etcd discovery backend; register
`/services/postgres-cluster/<id>` keys with `{"service_name":"postgres-cluster","addr":"host:5432"}`;
`etcdctl del` one key → the watch pushes a fresh snapshot → the next round picks the survivor and
runs on its pool; the departed endpoint's pool is reclaimed by the routing layer. Distinguish
servers with `SELECT inet_server_addr()` in the drill's queries.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Binding validation error `one of host or service-name must be set` | Neither key configured | Set `host` or `service-name`. |
| Bind-time error `tls.enabled=true conflicts with ...` | `tls.enabled=true` with `sslmode=disable`, or with `sslrootcert`/`sslcert`/`sslkey` also set | Pick one: change `sslmode`, or keep a single certificate key set. |
| Bind-time error `tls certificate keys (...) conflict with sslrootcert/...` | `tls.ca-file/cert-file/key-file` set together with `ssl*` cert keys (even with `tls.enabled=false`) | Keep a single certificate key set. |
| Startup fails with `startup ping failed` (wrapped as `failed to create gorm client`) | Wrong host/credentials, server down, or TLS mismatch | Fix config; check `sslmode` vs server posture; `ping-timeout` only bounds the wait. |
| Server requires TLS, connection refused | `sslmode=disable` default | Set `sslmode=require` (or a verify mode + `sslrootcert`, or the `tls.*` block). |
| `sslcert`/`sslkey` set but connection still plaintext | `sslmode` still `disable` — the keys are dead until the mode demands TLS | Raise `sslmode`. |
| Starts fine, first query fails `database ... does not exist` | `db` typo (a missing `db` fails the bind-time expr) — ping doesn't touch the db | Set `db` correctly. |
| Discovery client dials the config `host` | `service-name` unset — plain-DSN path | Set `service-name` (set `discovery` to the backend bean name). |
| No db.* spans/metrics/access log | starter-otel not imported | Import starter-otel; the observe plugin is always installed, so with providers present every operation declares its identity. |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Dialect-specific keys | 13 value tags (12 connection keys + the `tls` block; 6 keys inside it; shared keys in gormcore USAGE) |
| Required | 2 (`user`/`db`, expr `$ != ''`) + one of `host`/`service-name` |
| Quickstart external deps | 1 (PostgreSQL; +Jaeger for traces) |
| "Watch out" entries | 5 (tls/sslmode conflict guard, sslmode gating, tls vs ssl* cert keys, ping doesn't check db, connect_timeout rounding) |

Design suspects: `password` is optional (an empty string means no-password auth); TLS has two
certificate key sets (`sslrootcert`/`sslcert`/`sslkey` and `tls.*`), mixing the tls cert keys with
the ssl* keys is rejected at bind (regardless of `tls.enabled`), and `sslmode`/`tls.enabled` still
need to be paired by hand. Sub-second `connect-timeout` values round up, and DSN values with
whitespace are quoted.
