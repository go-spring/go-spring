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
              └─ Provide(NewPublisher, IndexArg name/config/driver).Name(name)
                   .Destroy((*Publisher).Close).As[messaging.Publisher]()

NewPublisher
  1. bundled DefaultDriver bean, registered unconditionally — the entry's `driver` key selects it or a company bean by name
  2. d.CreateConn: TLS build, amqp.DialConfig, connection-state bridge
  3. common.Probe when ping=true; a failed probe closes the connection and
     fails boot
  4. build the governed chain over the connection, then the publish chain
     (EnsureID + load-test marking) over it
  5. start the connection supervisor: watch the current connection's
     NotifyClose; on loss log a warning, drop the cached channels and redial
     through the same Driver (fixed 1s retry interval until it succeeds or
     Close)

Close (gs destroy)
  cancel the lifecycle ctx first (stopping the supervisor/reconnect loop and
  its dial), then the chain head's Release(): close every lazily opened channel
  and the current connection, and close the governance executor; wait for the
  supervisor to exit.
```

## 2. Published path

`Publish(ctx, topic, msg)`:

1. The envelope becomes an `amqp.Publishing`: payload, headers, the AMQP
   `MessageId` (the envelope's unique id), and the ordering key in the reserved
   `x-msg-key` header.
2. The message runs through the publish chain, then the governed chain:
   observe → rate limit/breaker → fault.
3. Inside the governed call a channel for the queue is opened lazily and the
   queue is declared; one channel is kept per queue. A cached channel that is
   closed, or a connection that was replaced, is discarded and a fresh channel
   is opened on the current connection. A channel that cannot be opened fails
   the call and is recorded like a failed publish.
4. The OTel propagator injects W3C trace context into the headers and the
   traffic propagator stamps the load-test marker (both no-ops without their
   instrumentation), then `PublishWithContext` sends on the default exchange,
   with the queue name as the routing key.

Retry stays zero (exactly once) by default ON PURPOSE: a publish is not
idempotent, so a retry is a second message. A governance `retry.*` rule does not re-send either;
set `retry-writes=true` on the instance to opt in (for publishes made idempotent by the caller), and
own that guarantee. The static baseline uses the
top-level `timeout` and `retry.*` keys.

After a connection drop the supervisor redials in the background; during the
outage `channel()` sees the closed connection and fails the call (a publish is
never silently re-sent and does not block waiting for recovery), and the first
`Publish` after recovery succeeds again.

`(*Publisher).Conn()` returns the current raw `*amqp.Connection`; publishing
through it bypasses the chain. A reconnect swaps it for a fresh pointer, so do
not hold the old value across a drop.

## 3. Configuration keys

All keys live under `spring.messaging.publisher.<name>.`.

### 3.1 Connection and probe

| Key | Type | Default | Behavior |
|---|---|---|---|
| `backend` | string | — | **Required**, must be `rabbitmq`. |
| `driver` | string | "" | Driver bean name for this entry. Empty inherits `spring.rabbitmq.producer.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. |
| `spring.rabbitmq.producer.default-driver` | string | "" | Family-level key on this implementation's own root, isolated from the shared `spring.messaging.publisher` table (no reserved instance name): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. Typo → the first entry that inherits it fails at boot. |
| `url` | string | — | **Required**; AMQP URL. The URL scheme selects the transport: `amqps://` negotiates TLS, `amqp://` is plaintext. |
| `vhost` | string | "" | Overrides the virtual host parsed from the URL. |
| `heartbeat` | duration | `10s` | Connection heartbeat interval; `0` is filled with `10s` by the SDK's DialConfig (not the server's interval); a negative value is rejected at bind time. |
| `ping` | bool | false | Startup connectivity check: open and close one channel after the driver returns; failure fails boot. No `ping-timeout` key — the SDK channel call takes no ctx. |
| `health` | bool | true | Contribute a readiness/startup indicator (`rabbitmq-producer:<name>`, probe = `(*Publisher).Ping`). |

### 3.2 TLS

TLS itself is chosen by the `url` scheme; `tls.enabled` only decides whether the
custom TLS configuration below is loaded:

- `amqps://` + `tls.enabled=true`: perform the TLS handshake with the settings
  below.
- `amqps://` + `tls.enabled=false`: still uses TLS, but with the SDK's default
  TLS configuration (URI query settings or system roots); the keys below are
  ignored.
- `amqp://`: plaintext regardless of `tls.enabled`.

| Key | Type | Default | Behavior |
|---|---|---|---|
| `tls.enabled` | bool | false | Build and apply the custom TLS settings below; it does not itself turn TLS on. |
| `tls.cert-file` / `tls.key-file` | string | "" | mTLS client certificate pair; effective only with `tls.enabled=true`. |
| `tls.ca-file` | string | "" | CA used to verify the server; effective only with `tls.enabled=true`. |
| `tls.server-name` | string | "" | SNI / verification name; effective only with `tls.enabled=true`. |
| `tls.insecure-skip-verify` | bool | false | Skip verification (never in production); effective only with `tls.enabled=true`. |

### 3.3 Governance baseline

| Key | Type | Default | Behavior |
|---|---|---|---|
| `timeout` | duration | unset | Static call timeout when no pushed rule names one. |
| `retry.*` | block | none | Static retry schedule; absent = exactly once. Takes effect on publishes only with `retry-writes=true`. |
| `retry-writes` | bool | false | Lifts the no-retry guard on publishes: only when true does a governance retry re-send; A retry rule without it never re-sends; with it, duplicates are the configurer's responsibility. |

## 4. Governance and observability

- The service label is `rabbitmq:<vhost>` when `vhost` is set, otherwise
  `rabbitmq:<url redacted by RedactURL>`. All publisher instances over the same
  label share limiter/breaker state.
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
| TLS handshake uses default roots / `tls.*` has no effect | `amqps://` used with `tls.enabled=false` | Set `tls.enabled=true` to load the custom TLS configuration. |
| Publish retried/duplicated | `retry.*` declared with `retry-writes=true` | A publish is not idempotent; leave `retry-writes=false` or remove the retry schedule. |
| Publishes keep failing after a broker restart | Historical issue; a closed connection now triggers automatic reconnect | Look for `rabbitmq publisher connection lost; reconnecting` / `rabbitmq publisher reconnected` in the log; publishes fail with connection closed until reconnected, then succeed. |
| No rate limit despite governance rules | Publishing through `Publisher.Conn()` or `SetPublishWrapper` bypassing the chain | Use `Publish`; layers must delegate to the head they are handed. |
| No traces/metrics | `starter-otel` not imported | The executor and connection-state counter ride the OTel globals. |

## 6. Design Notes

- Each instance registers a health indicator by default (`health=true`): name
  `rabbitmq-producer:<name>`, probe over `(*Publisher).Ping` (open+close a
  channel, bounded by the caller's ctx), readiness + startup groups via the
  collector default (never liveness).
- `Conn()` returns the current raw connection: AMQP features outside the
  abstraction (exchanges, publisher confirms) need the real connection; a
  reconnect swaps it for a fresh pointer, so do not hold the old value across a
  drop.
- Recovery retries at a fixed 1s interval with no new config key and no retry
  cap, until it succeeds or Close; recovery never replays business publishes (a
  publish still runs once).
- A custom `Driver` replaces only producer connection assembly; governance
  stays one step up, in the Publisher bean.
