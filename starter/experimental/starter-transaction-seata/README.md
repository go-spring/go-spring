# starter-transaction-seata

Connects a Go-Spring application to a [Seata](https://seata.apache.org/)
Transaction Coordinator (TC): the client half of Seata's AT / TCC / XA modes,
interoperating with a `seata-server` the way a Java participant does. Built on
[seata-go](https://github.com/seata/seata-go) v1.2.0.

```go
import _ "go-spring.org/starter-transaction-seata"
```

```properties
spring.transaction.seata.application-id=order-svc
spring.transaction.seata.tx-service-group=order_tx_group
spring.transaction.seata.tc-group=default
spring.transaction.seata.tc-address=127.0.0.1:8091
```

## What it contributes

| Bean | Role |
|---|---|
| `*Client` | The process-wide seata-go client. Its construction **is** the init — TM, RM, the AT/XA drivers and the TC remoting are ready once the bean exists. Business code never holds it; exported as a `gs.Rooter` so the container constructs it at startup. |
| `gs.Runner` | Registers every bean exported as `rm.TwoPhaseInterface` with the TC, once wiring is complete. A refused resource fails startup. |

Everything else is seata-go used directly — this starter adds no vocabulary of
its own:

```go
err := tm.WithGlobalTx(ctx, &tm.GtxConfig{Name: "PlaceOrder", Timeout: time.Minute},
    func(ctx context.Context) error {
        proxy, _ := tcc.NewTCCServiceProxy(accountTCC)
        _, err := proxy.Prepare(ctx, "order-1")
        return err
    })
```

A TCC resource is an ordinary bean exported for the Runner:

```go
type accountTCC struct{ /* ... */ }
func (a *accountTCC) Prepare(ctx context.Context, params interface{}) (bool, error) { /* ... */ }
func (a *accountTCC) Commit(ctx context.Context, bac *tm.BusinessActionContext) (bool, error) { /* ... */ }
func (a *accountTCC) Rollback(ctx context.Context, bac *tm.BusinessActionContext) (bool, error) { /* ... */ }
func (a *accountTCC) GetActionName() string { return "AccountService" }

gs.Provide(&accountTCC{}).As[rm.TwoPhaseInterface]()
```

## Configuration

| Key | Default | Meaning |
|---|---|---|
| `spring.transaction.seata.enabled` | `true` | Contribute the beans. |
| `spring.transaction.seata.application-id` | — | **Required.** How the TC addresses this participant. |
| `spring.transaction.seata.tx-service-group` | — | **Required.** The transaction group this application belongs to. |
| `spring.transaction.seata.tc-group` | `default` | The TC cluster name the group maps to (Seata's `service.vgroup-mapping`). |
| `spring.transaction.seata.tc-address` | — | **Required.** TC cluster address list, `host:port` entries separated by commas (Seata's `service.grouplist`). gs makes you state it: seata-go's built-in fallback address is the wrong default for a cloud deployment. |
| `spring.transaction.seata.tm.commit-retry-count` | `3` | TM retries for an unacknowledged global commit. |
| `spring.transaction.seata.tm.rollback-retry-count` | `3` | The same for a global rollback. |
| `spring.transaction.seata.tm.default-global-transaction-timeout` | `60s` | Timeout of a global transaction begun without an explicit one. |

Every other seata-go setting (RM reporting, undo serialization, XA, getty
sessions) stays at seata-go's own default.

No TLS key exists. `github.com/seata/seata-go` v1.2.0 builds its getty TCP client in
`pkg/remoting/getty/rpc_client.go` with a fixed option list (server address, connection
number, reconnect interval, task pool) and its remoting `Config` has no TLS field, so the
TC connection is plain TCP and the starter has nothing to expose. `tc-address` is the only
key that reaches the connection.

## AT mode

AT intercepts SQL in the driver, so the datasource must be opened on Seata's
driver — that is [starter-transaction-seata-gorm](../starter-transaction-seata-gorm)
(MySQL). With only this starter imported and no TCC resource, the TC is reached
lazily: an unreachable TC surfaces on the first global transaction, not at
startup. Two paths contact the TC during startup instead: an AT datasource
registers itself with the TC on open, and every `rm.TwoPhaseInterface` bean is
registered by this starter's `gs.Runner` — both fail startup when the TC is
down (each RM registration waits up to seata-go's default 30s request timeout).

## Relation to the in-process coordinators

`starter-transaction-at-gorm` / `-tcc` / `-saga` run a transaction inside one
process with no TC. This starter talks to a TC so participants in **other
processes** join the same global transaction. The two do not mix: a context
carries either an in-process coordinator's XID or Seata's.

Not done here: XID propagation across service boundaries (HTTP headers,
messaging properties) on gs's own propagator — until that lands, a remote
participant joins a global transaction only if the caller's framework carries
the XID itself.
