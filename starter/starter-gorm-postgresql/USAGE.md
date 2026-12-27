# starter-gorm-postgresql Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). Anchored to [examples/load/](examples/load/),
[example-health/](example-health/), [examples/governance/source.go](examples/governance/source.go), [example-otel/](example-otel/) and
[example-cloudnative/](example-cloudnative/). **GORM semantics are [gorm's](https://gorm.io/docs/);
PostgreSQL connection-string semantics are [pgx's](https://github.com/jackc/pgx/blob/master/connstring.go)
(libpq-compatible, incl. `sslmode`)** — this doc covers the binding surface and the go-spring increment
(wiring, discovery, TLS, observe, health).

**Activation**: one client bean (named `<name>`) per `spring.gorm.<name>` entry
(`OnProperty` prefix check on `spring.gorm`). The entry's `backend` names this dialect; entries
naming another backend are left to their own starter. No `enabled` key. Shared lifecycle (wrapper, pool, observe plugin, health,
per-instance Driver wiring, the 10 `Common` keys) is documented in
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
  ├─ OnProperty("spring.gorm") fires; conf.BindByBackend binds the entries whose backend is this dialect, one Config per <name>
  ├─ per instance: build(ctx, c)
  │    ├─ host/service-name presence check (one must be set)
  │    ├─ DSN(): "host=.. port=.. user=.. password=.. dbname=.. sslmode=.." (+ optional parts)
  │    └─ discovery (service-name set, mesh off): build the governed loadbalance chain + resolver,
  │         resolve the first live endpoint as the SEED, parse pgx.ParseConfig(DSN over the seed),
  │         and hand gormcore an OpenEndpoint(addr) opener (one pgx config copy + stdlib.OpenDB per
  │         endpoint; the pgx DialFunc only carries the round's connect budget)
  ├─ DefaultDriver.CreateClient (selected by ${driver}): gormcore.Open: gorm.Open over the seed -> applyPoolSQL (pool knobs)
  │    -> observe plugin (db.system=postgresql) -> governance: resilience/fault executor callbacks
  │       on resource "gorm:postgresql:<host|service-name>" -> *DB bean
  ├─ if ping: startup probe: gormcore.HealthCheck (bounded by ping-timeout)
  ├─ Provide *DB .Name(<entry>).Destroy((*DB).Destroy)
  ├─ health indicator "gorm:postgresql:<name>" exported as health.Indicator
  └─ DB.Destroy (SIGTERM): executor close -> close every endpoint pool
```

**One query, layer by layer** (starter-otel imported):
`db.WithContext(ctx).Exec("SELECT 1")` → the gorm observe plugin runs its before-callback on the
statement's context and DECLARES the operation (name, `db.system=postgresql`, `db.operation`, SQL) →
resilience callbacks wrap the processor and EMIT the signals: the call span (`db.system=postgresql`),
the call-level `db.client.operation.duration`, the attempt-level `db.client.attempt.duration`,
`db.client.active_requests`, and one access log record (level from the wrapper `observability`
field, default `brief`) → the routing ConnPool reads the peer the round picked and takes a conn from
THAT endpoint's own `*sql.DB` (a retry re-picks, so it can land on another endpoint) → pgx executes.

**Why one pool per endpoint**: `database/sql` decides which physical connection a statement uses
itself, so a single pool cannot honour a per-round address. The starter parses the pgx config once
(over the seed endpoint) and opens one `*sql.DB` per discovered `host:port` from a config copy with
`Host`/`Port` swapped (`stdlib.OpenDB`). In discovery mode the configured `host`/`port` are replaced
by the resolved seed, so they need not be real addresses; gorm opens over the seed without
connecting at construction (automatic ping is disabled, and no version probe runs), so the seed
only has to be reachable when a query actually falls back to its pool.

---

## 3. Per-key behavior reference

PostgreSQL-specific keys under `spring.gorm.<name>.*` (the 10 shared `Common` keys are in
[starter-gorm's USAGE](../starter-gorm/USAGE.md)):

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `host` | string | — | DSN `host=`. Required **unless** `service-name` is set. ⚠ In discovery mode it is dead (never dialed) but still parsed. | Neither host nor service-name → build error `one of host or service-name must be set`. |
| `port` | string | `5432` | DSN `port=`. ⚠ Discovery mode: never dialed but must parse as a valid TCP port (`pgx.ParseConfig` runs first). | Non-numeric port fails the build even in discovery mode. |
| `user` | string | — | DSN `user=`. **Required** (no expr validation). | Auth failure on the first query (or the startup probe with `ping=true`). |
| `password` | string | — | DSN `password=`. **Required.** Values containing spaces break the space-separated DSN — no quoting/escaping is applied. | Auth failure, or DSN parse error for spaced passwords. |
| `db` | string | — | DSN `dbname=`. **Required.** | Ping passes; first query fails (`does not exist` / wrong db). |
| `sslmode` | string | `disable` | DSN `sslmode=` — the primary TLS switch (libpq values: `disable`/`allow`/`prefer`/`require`/`verify-ca`/`verify-full`; semantics per [pgx/libpq](https://www.postgresql.org/docs/current/libpq-connect.html#LIBPQ-CONNECT-SSLMODE)). A `tls.*` block (added 2026-08, symmetric with mysql) injects a `*tls.Config` into the pgx connection; `sslmode` still decides whether TLS negotiates — `tls.enabled=true` with `sslmode=disable` is rejected at startup. | Left at `disable` against a TLS-only server → connection refused; `tls.enabled` + `sslmode=disable` → loud startup error. |
| `sslrootcert` | string | "" | DSN `sslrootcert=` (PEM CA path). Meaningful for `verify-ca`/`verify-full`. | Unreadable path → pgx connection error at first use. |
| `sslcert` / `sslkey` | string | "" | DSN `sslcert=` / `sslkey=` (client-cert pair) for mTLS auth. ⚠ Supplying them while `sslmode=disable` does nothing — dead keys until the mode demands TLS. | Pair set without sslmode bump → silently plaintext. |
| `timezone` | string | "" | DSN `TimeZone=` (literal capital-T parameter, as the gorm postgres driver expects). Sets the session time zone. | Unset = server default. |
| `connect-timeout` | duration | 0 | DSN `connect_timeout=` in whole **seconds** (rounded **up**: 500ms → 1, 2500ms → 3 — added 2026-08; truncation would turn sub-second into 0 = unbounded). | 0 = no explicit bound (OS default). |

Dialect-specific ⚠ couplings: `sslmode` gates `sslrootcert`/`sslcert`/`sslkey`; `tls.enabled` + `sslmode=disable` → startup error; discovery mode kills
`host`/`port` dialing but not their parsing; DSN values with spaces are unescapable through these keys.

Config-audit (value tags in this starter): `host`, `port`, `user`, `password`, `db`, `sslmode`,
`timezone`, `connect-timeout`, `sslrootcert`, `sslcert`, `sslkey`, `tls.*` — all and only the table above.

---

## 4. Verification & fault drills

### 4.1 Baseline

```bash
curl -i 127.0.0.1:9370/readyz                       # gorm:postgresql:primary indicator UP
curl -s 127.0.0.1:9464/metrics | grep db_client_operation_duration
```

### 4.2 TLS drill

1. Point `sslmode=verify-full` + `sslrootcert` at your CA and restart; with `ping=true` the
   startup probe (`ping-timeout` bound) fails fast if negotiation fails; with the default
   `ping=false` the first query fails.
2. Verify server-side: `SELECT ssl, version FROM pg_stat_ssl WHERE pid = pg_backend_pid();`
   returns `ssl | TLSv1.3`.
3. Negative check: flip `sslmode=disable` against a TLS-only server → connection error on the
   startup probe (`ping=true`) or the first query.

### 4.3 Wrong-db drill

Remove `db` (or typo it): the app still starts — construction does not connect by default
(`ping=false`) — then `AutoMigrate` in `Init` fails with `database "x" does not exist`. Keep `db` in
the required set.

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
| Build error `one of host or service-name must be set` | Neither key configured | Set `host` or `service-name`. |
| Build fails in discovery mode with a port/DSN parse error | Dummy `port` not a valid port (`pgx.ParseConfig` runs before the dial swap) | Keep a plausible `port=5432`. |
| Startup fails `gorm ping:` | Wrong host/credentials, server down, or TLS mismatch | Fix config; check `sslmode` vs server posture; `ping-timeout` only bounds the wait. |
| Server requires TLS, connection refused | `sslmode=disable` default | Set `sslmode=require` (or a verify mode + `sslrootcert`). |
| `sslcert`/`sslkey` set but connection still plaintext | `sslmode` still `disable` — the keys are dead until the mode demands TLS | Raise `sslmode`. |
| Starts fine, first query fails `database ... does not exist` | `db` missing/typo — ping doesn't touch the db | Set `db` correctly. |
| Password with a space breaks startup | Space-separated DSN, no quoting applied | Change the password or raise as a design issue. |
| Discovery client dials the config `host` | `service-name` unset — plain-DSN path | Set `service-name` (set `discovery` to the backend bean name). |
| No db.* spans/metrics/access log | starter-otel not imported | Import starter-otel; the observe plugin is always installed, so with providers present every operation declares its identity. |
| `connect_timeout` seems ignored for sub-second values | Truncated to whole seconds (1500ms → 1) | Use whole-second durations. |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 12 dialect-specific (+10 shared Common, +1 wrapper `observability`) |
| Required | 3 (`user`/`password`/`db`) + one of `host`/`service-name` |
| Quickstart external deps | 1 (PostgreSQL; +Jaeger for traces) |
| "Watch out" entries | 6 (tls/sslmode conflict guard, sslmode gating, dummy-port parsing, ping doesn't check db, spaced passwords, connect_timeout rounding) |

Design suspects: `user`/`password`/`db` lack expr `Require` validation (empty values surface as
driver errors at ping/first-query); no DSN value escaping for spaced passwords.
(The mysql/postgres TLS vocabulary mismatch and the sub-second `connect-timeout` truncation
were fixed 2026-08: a `tls.*` block now exists and sub-second values round up.)
