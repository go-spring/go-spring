# starter-transaction-seata-gorm

gorm clients whose MySQL statements participate in Seata **AT** global
transactions. Each entry under `spring.transaction.seata.datasource` becomes
one `*gormcore.DB` — the same governed bean `starter-gorm-mysql` produces
(observe plugin, resilience callbacks, health, `Destroy`) — opened on
seata-go's `seata-at-mysql` driver, which captures before-images, writes undo
logs and registers a branch with the TC on local commit whenever the
statement's context carries a Seata XID.

```go
import _ "go-spring.org/starter-transaction-seata-gorm" // registers the Seata client too
```

```properties
spring.transaction.seata.application-id=order-svc
spring.transaction.seata.tx-service-group=order_tx_group
spring.transaction.seata.tc-address=127.0.0.1:8091

spring.transaction.seata.datasource.order.user=root
spring.transaction.seata.datasource.order.password=secret
spring.transaction.seata.datasource.order.addr=127.0.0.1:3306
spring.transaction.seata.datasource.order.db=order
```

```go
type Service struct {
    DB *gormcore.DB `autowire:"seata.order"`
}

err := tm.WithGlobalTx(ctx, &tm.GtxConfig{Name: "PlaceOrder", Timeout: time.Minute},
    func(ctx context.Context) error {
        return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error { /* ... */ })
    })
```

## What you need to know

- **MySQL only.** seata-go's AT driver wraps `go-sql-driver/mysql`.
- **The business database needs Seata's `undo_log` table** (from Seata's
  official `mysql.sql`, client side). The starter does not create it — unlike
  the in-process `starter-transaction-at-gorm`, whose table is its own.
- **The TC must be up when the datasource opens.** seata-go registers every AT
  datasource with the TC on open; a refused or unreachable registration fails
  the bean, and so startup, rather than leaving a datasource whose branches
  the coordinator does not know about.
- **No retry inside a global transaction.** A statement whose context carries a
  Seata XID runs once however the label's retry policy is configured: its
  local commit has already registered a branch, and a repeat would register a
  second one for the same effect. Outside a global transaction the policy
  applies as for any gorm client.
- **Same keys as a `spring.gorm` entry with `backend=mysql`, minus two.** Connection, pool, `ping`,
  `health` keys are identical, so moving a datasource under Seata AT is a
  change of prefix. `tls` and `service-name` are **rejected at bind time**: the
  Seata driver wraps the plain go-sql-driver connector with the DSN alone, so a
  registered TLS config or a discovery dialer would never reach the connection.
- **Bean name** is `seata.<entry>`; health indicators are `gorm:seata:<entry>`.
  The governance label is `gorm:mysql` — the same database.

## Smoke test

`examples/basic/wiring_test.go/check.sh` brings up MySQL and a `seata-server` via docker compose and
runs the examples/basic/wiring_test.go, which drives AT commit / rollback and TCC confirm / cancel
against the real TC, asserts row state, undo-log cleanup and the TC's branch
callbacks, prints `== SEATA SMOKE OK ==`, and exits non-zero on any deviation.

## Relation to the in-process coordinators

`starter-transaction-at-gorm` / `-tcc` / `-saga` are single-process equivalents
with no TC. This starter is for participants in other processes joining the
same global transaction; the two do not mix — a context carries either an
in-process coordinator's XID or Seata's. TCC and Saga participants use their
ordinary datasources and need only `starter-transaction-seata`.
