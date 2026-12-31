# starter-rocketmq producer — Usage Reference

Detailed reference for the outbound RocketMQ starter. Overview:
[README.md](README.md). Inbound side: [../consumer](../consumer). Connection
keys and identity values are shared with the consumer through
[../common](../common).

**Activation**: importing the package and declaring at least one
`spring.messaging.publisher.<name>` property. The module is
`gs.Module(gs.OnProperty("spring.messaging.publisher"))`; only entries whose
`backend` is `rocketmq` are claimed. Each entry becomes one `messaging.Publisher`
bean. Each instance also registers a readiness/startup health indicator (named
`rocketmq-producer:<name>`) by default; `health=false` opts out.

## 1. Bean lifecycle

```
import _ "go-spring.org/starter-rocketmq/producer"
  └─ gs.Module(OnProperty("spring.messaging.publisher")) fires
        └─ conf.BindByBackend("${spring.messaging.publisher}", "rocketmq")
              └─ Provide(NewPublisher, IndexArg name/config/driver).Name(name)
                   .Destroy((*Publisher).Close).As[messaging.Publisher]()

NewPublisher
  1. bundled DefaultDriver bean, registered unconditionally — the entry's `driver` key selects it or a company bean by name
  2. d.CreateProducer: credential-pair check, producer options, NewProducer, Start
  3. common.Probe when ping=true: TCP sweep of the name servers under
     ping-timeout; failure shuts the just-created producer down and fails boot
  4. build the governed chain over the producer, then the publish chain
     (EnsureID + load-test marking)

Close (gs destroy)
  the chain head's Release(): the producer is shut down at the raw tail.
```

## 2. Published path

`Publish(ctx, topic, msg)`:

1. The envelope becomes a `primitive.Message`: topic chosen per call, payload,
   `Key` via `WithKeys`, each header as a user property.
2. The publish chain adds the message id and the load-test marker.
3. The message runs through the governed chain: observe → rate limit/breaker →
   fault → `SendSync`; W3C trace context is injected into the user properties
   with the attempt ctx.
4. The executor is the single emitter: span, duration metrics, calls counter and
   the access log.

Retry stays zero (exactly once) by default ON PURPOSE: a publish is not
idempotent, so a retry is a second message. The SDK's own `retry` is a separate
knob; do not enable both.

## 3. Configuration keys

All keys live under `spring.messaging.publisher.<name>.`.

### 3.1 Connection and probe

| Key | Type | Default | Behavior |
|---|---|---|---|
| `backend` | string | — | **Required**, must be `rocketmq`. |
| `driver` | string | "" | Driver bean name for this entry. Empty inherits `spring.rocketmq.producer.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. |
| `spring.rocketmq.producer.default-driver` | string | "" | Family-level key on this implementation's own root, isolated from the shared `spring.messaging.publisher` table (no reserved instance name): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. Typo → the first entry that inherits it fails at boot. |
| `name-servers` | list | — | **Required** (at least one); RocketMQ NameServer addresses. |
| `instance-name` | string | "" | Client instance name; empty = SDK default. |
| `access-key` / `secret-key` | string | "" | ACL credentials; must be set together or both empty. |
| `ping` | bool | false | Startup TCP probe: first reachable name server wins, one `ping-timeout` budget for the whole sweep; failure fails boot. |
| `ping-timeout` | duration | `1500ms` | Budget of the startup probe. |
| `health` | bool | true | Contribute a readiness/startup indicator (`rocketmq-producer:<name>`, probe = `(*Publisher).Ping`). |

No TLS key exists. `github.com/apache/rocketmq-client-go/v2` v2.1.2 has no TLS support: it
imports no `crypto/tls` and dials name servers and brokers through
`net.Dialer.DialContext` on a plain TCP connection (`internal/remote/tcp_conn.go`), so the
starter has nothing to expose. `access-key`/`secret-key` are ACL credentials, not transport
security.

### 3.2 Governance baseline

| Key | Type | Default | Behavior |
|---|---|---|---|
| `timeout` | duration | unset | Static call timeout when no pushed rule names one. |
| `connect-timeout` | duration | unset | Static per-attempt connection budget. |
| `retry.*` | block | none | Static retry schedule; absent = exactly once. |

The baseline is top-level, not nested under `governance`: RocketMQ has no
top-level `connect-timeout` key of its own.

## 4. Governance and observability

- The service label is `rocketmq:<comma-joined name-servers>`. Publisher
  instances over the same list share limiter/breaker state.
- Each publish declares `messaging.system=rocketmq`,
  `messaging.operation=send`, and the topic as detail (never a metric label).
- The access log tag is `rocketmq.access`.
- The producer group is `go-spring-<name>`, derived from the instance name.

## 5. Health probe

`(*Publisher).Ping` is a bounded TCP dial sweep of the configured name servers,
using the caller's context deadline (one second when none is set). It reports
name-server reachability, not a broker round trip: rocketmq-client-go exposes no
liveness call on its public `Producer` interface, and a send would publish a
message. ACL errors and a dropped broker surface on first use.

## 6. Troubleshooting

| Symptom | Likely cause | Fix |
|---|---|---|
| Boot fails `rocketmq name server probe failed on` | Wrong/unreachable `name-servers` | Fix the list; the probe runs only with `ping=true`. |
| Boot fails `access-key and secret-key must be set together` | One-sided ACL key | Set both or neither. |
| Publish retried/duplicated | `retry.*` declared | A publish is not idempotent; remove the retry schedule. |
| No traces/metrics | `starter-otel` not imported | The executor rides the OTel globals. |
| SDK logs missing | The starter does not bridge rlog | Look at stderr and set `ROCKETMQ_GO_LOG_LEVEL`. |

## 7. Design Notes

- Each instance registers a health indicator by default (`health=true`): name
  `rocketmq-producer:<name>`, probe over `(*Publisher).Ping`, readiness + startup
  groups via the collector default (never liveness).
- The raw producer is package-private: the Publisher is the only governed entry.
- A custom `Driver` replaces only producer assembly; governance stays one step
  up, in the Publisher bean.
