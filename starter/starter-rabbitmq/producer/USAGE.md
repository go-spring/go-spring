# starter-rabbitmq producer — Usage Reference

Detailed reference for the outbound RabbitMQ starter. Overview:
[README.md](README.md). Inbound side: [../consumer](../consumer).
Connection keys and message identity are shared with the consumer through
[../common](../common).

**Activation**: importing the package and declaring at least one
`spring.messaging.publisher.<name>` property. The module is
`gs.Module(gs.OnProperty("spring.messaging.publisher"))`; only entries whose
`backend` is `rabbitmq` are claimed. Each entry becomes one `messaging.Publisher`
bean. Each instance also registers a readiness/startup health indicator (named
`rabbitmq-producer:<name>`) by default; `health=false` opts out.

## 1. Bean lifecycle

```
import _ "go-spring.org/starter-rabbitmq/producer"
  └─ gs.Module(OnProperty("spring.messaging.publisher")) fires
        └─ conf.BindByBackend("${spring.messaging.publisher}", "rabbitmq")
              └─ Provide(newPublisher, IndexArg name/config/driver).Name(name)
                   .Destroy((*Publisher).Close).As[messaging.Publisher]()

newPublisher
  1. bundled DefaultDriver bean, registered unconditionally — the entry's `driver` key selects it or a company bean by name
  2. d.CreateConn: TLS build, amqp.Dial/DialConfig, connection-state bridge
  3. common.Probe when ping=true; a failed probe closes the connection and
     fails boot
  4. build the governed chain over the connection, then the publish chain
     (EnsureID + load-test marking) over it

Close (gs destroy)
  close every lazily opened channel, then the connection.
```

## 2. Published path

`Publish(ctx, topic, msg)`:

1. The envelope becomes an `amqp.Publishing`: payload, headers, the AMQP
   `MessageId` (the envelope's unique id), and the ordering key in the reserved
   `x-msg-key` header.
2. A channel for the topic is opened lazily and the queue is declared; one
   channel is kept per topic.
3. The OTel propagator injects W3C trace context into the headers; the traffic
   propagator stamps the load-test marker (both no-ops without their
   instrumentation).
4. The message runs through the publish chain, then the governed chain:
   observe → rate limit/breaker → fault → `PublishWithContext` on the default
   exchange, with the queue name as the routing key.

Retry stays zero (exactly once) by default ON PURPOSE: a publish is not
idempotent, so a retry is a second message. The static baseline uses the
top-level `timeout`, `connect-timeout` and `retry.*` keys.

`(*Publisher).Conn` is the raw `*amqp.Connection`; publishing through it bypasses
the chain.

## 3. Configuration keys

All keys live under `spring.messaging.publisher.<name>.`.

### 3.1 Connection and probe

| Key | Type | Default | Behavior |
|---|---|---|---|
| `backend` | string | — | **Required**, must be `rabbitmq`. |
| `driver` | string | "" | Driver bean name for this entry. Empty inherits `spring.rabbitmq.producer.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. |
| `spring.rabbitmq.producer.default-driver` | string | "" | Family-level key on this implementation's own root, isolated from the shared `spring.messaging.publisher` table (no reserved instance name): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. Typo → the first entry that inherits it fails at boot. |
| `url` | string | — | **Required**; AMQP URL. Use `amqps://` or `tls.enabled=true` for TLS. |
| `vhost` | string | "" | Overrides the virtual host parsed from the URL. |
| `heartbeat` | duration | `10s` | Connection heartbeat interval; `0` uses the server default. |
| `ping` | bool | false | Startup connectivity check: open and close one channel after the driver returns; failure fails boot. No `ping-timeout` key — the SDK channel call takes no ctx. |
| `health` | bool | true | Contribute a readiness/startup indicator (`rabbitmq-producer:<name>`, probe = `(*Publisher).Ping`). |

### 3.2 TLS

| Key | Type | Default | Behavior |
|---|---|---|---|
| `tls.enabled` | bool | false | Enable transport encryption. |
| `tls.cert-file` / `tls.key-file` | string | "" | mTLS client certificate pair. |
| `tls.ca-file` | string | "" | CA used to verify the server. |
| `tls.server-name` | string | "" | SNI / verification name. |
| `tls.insecure-skip-verify` | bool | false | Skip verification (never in production). |

### 3.3 Governance baseline

| Key | Type | Default | Behavior |
|---|---|---|---|
| `timeout` | duration | unset | Static call timeout when no pushed rule names one. |
| `connect-timeout` | duration | unset | Static per-attempt connection budget. |
| `retry.*` | block | none | Static retry schedule; absent = exactly once. |

## 4. Governance and observability

- The service label is `rabbitmq:<vhost>` when `vhost` is set, otherwise
  `rabbitmq:<url>`. All publisher instances over the same label share
  limiter/breaker state.
- Each publish declares the operation (`messaging.system=rabbitmq`,
  `messaging.operation=send`, destination as detail) and runs under the
  executor, which emits the span, duration metrics, calls counter and the access
  log.
- The access log tag is `rabbitmq.access`.
- A custom Driver sets `Observe` on `DefaultDriver` to replace the
  direction-scoped OTel observer; otherwise the starter creates one for the
  `go-spring.org/starter-rabbitmq/producer` scope.

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---|---|---|
| Boot fails `failed to open probe channel` | Unreachable broker, bad auth/TLS, wrong vhost | Fix connectivity or credentials; the probe runs only with `ping=true`. |
| Publish retried/duplicated | `retry.*` declared | A publish is not idempotent; remove the retry schedule. |
| No rate limit despite governance rules | Publishing through `Publisher.Conn` or `SetPublishWrapper` bypassing the chain | Use `Publish`; layers must delegate to the head they are handed. |
| No traces/metrics | `starter-otel` not imported | The executor and connection-state counter ride the OTel globals. |

## 6. Design Notes

- Each instance registers a health indicator by default (`health=true`): name
  `rabbitmq-producer:<name>`, probe over `(*Publisher).Ping` (open+close a
  channel, bounded by the caller's ctx), readiness + startup groups via the
  collector default (never liveness).
- `Conn` stays exported: AMQP features outside the abstraction (exchanges,
  publisher confirms) need the real connection.
- A custom `Driver` replaces only producer connection assembly; governance
  stays one step up, in the Publisher bean.
