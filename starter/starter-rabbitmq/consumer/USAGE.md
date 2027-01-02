# starter-rabbitmq consumer — Usage Reference

Detailed reference for the inbound RabbitMQ starter. Overview:
[README.md](README.md). Outbound side: [../producer](../producer).
Connection keys and message identity are shared with the producer through
[../common](../common).

**Activation**: importing the package and declaring at least one
`spring.messaging.consumer.<name>` property. The module is
`gs.Module(gs.OnProperty("spring.messaging.consumer"))`; only entries whose
`backend` is `rabbitmq` are claimed. Each entry becomes one `gs.Server`. Each
instance also registers a readiness/startup health indicator (named
`rabbitmq-consumer:<name>`) by default; `health=false` opts out.

## 1. Bean lifecycle

```
import _ "go-spring.org/starter-rabbitmq/consumer"
  └─ gs.Module(OnProperty("spring.messaging.consumer")) fires
        └─ conf.BindByBackend("${spring.messaging.consumer}", "rabbitmq")
              └─ Provide(NewConsumer, IndexArg name/config/driver/middleware)
                   .Name("messaging.consumer." + name).As[gs.Server]()

NewConsumer
  1. bundled DefaultDriver bean, registered unconditionally — the entry's `driver` key selects it or a company bean by name
  2. d.CreateConn: TLS build, amqp.Dial/DialConfig, connection-state bridge
  3. common.Probe when ping=true; a failed probe closes the connection and
     fails boot
  4. build the inbound handle (observe → admission → handler); wrap the single
     application handler with recover + optional middleware

Run  — declare+consume every queue first, then signal readiness, then start
       one delivery loop per queue and block until ctx is cancelled or Stop is
       called. QueueDeclare and Consume are synchronous, so readiness means the
       consumers are already subscribed and a binding failure fails startup.
       The delivery loops start only after the readiness barrier, so no message
       is handled before the application is ready. Errors before the barrier
       are intercepted by the kernel, and a cancellation before the barrier
       still waits for it before returning, so the barrier cannot hang.
       After readiness, a dropped connection or delivery stream is logged at
       warn and recovered in place: when the connection is dead Run redials
       through the same Driver (fixed 1s retry interval until it succeeds or
       the consumer stops), redeclares and resubscribes every queue and starts
       a fresh generation of delivery loops; when the connection is still open
       (only a channel failed) it resubscribes over that connection. The health
       probe reports DOWN until the live connection/subscriptions are back.
       Run only starts and blocks; the once-guarded cleanup belongs to Stop:
       mark the consumer closing, cancel the wait (which also stops the
       recovery loop and its dial), close every channel (ending the delivery
       streams), wait for the loops and close the current connection; Stop is
       therefore idempotent and returns the connection close error.
```

## 2. Delivery semantics

Each queue is consumed on its own channel, and every delivery runs
synchronously on that channel's loop:

1. The trace context is extracted from the AMQP headers; the traffic
   propagator restores the load-test marker.
2. The delivery runs through the inbound handle: observe → admission (rate
   limit / bulkhead / fault) → handler.
3. A successful handling **acks**. A handler error or a governance refusal
   **nacks with requeue**, so the broker redelivers. A refusal waits first
   (bounded, 500ms–5s): RabbitMQ requeues to the FRONT of the queue, so an
   immediate nack would spin; the unacked message also applies backpressure.

The message mapping preserves Key, Payload and Headers; the ordering key rides
the reserved `x-msg-key` header and is lifted back into `Message.Key`. The queue
the message came from is passed to the handler as the topic.

A RabbitMQ queue already IS the consumer group: there is no group key.
Competing consumers arise from several instances consuming the same queue.

## 3. Configuration keys

All keys live under `spring.messaging.consumer.<name>.`.

### 3.1 Connection and probe

| Key | Type | Default | Behavior |
|---|---|---|---|
| `backend` | string | — | **Required**, must be `rabbitmq`. |
| `driver` | string | "" | Driver bean name for this entry. Empty inherits `spring.rabbitmq.consumer.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. |
| `spring.rabbitmq.consumer.default-driver` | string | "" | Family-level key on this implementation's own root, isolated from the shared `spring.messaging.consumer` table (no reserved instance name): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. Typo → the first entry that inherits it fails at boot. |
| `url` | string | — | **Required**; AMQP URL. The URL scheme selects the transport: `amqps://` negotiates TLS, `amqp://` is plaintext. |
| `vhost` | string | "" | Overrides the virtual host parsed from the URL. |
| `heartbeat` | duration | `10s` | Connection heartbeat interval; `0` is filled with `10s` by the SDK's DialConfig (not the server's interval); a negative value is rejected at bind time. |
| `ping` | bool | false | Startup connectivity check: open and close one channel after the driver returns; failure fails boot. No `ping-timeout` key — the SDK channel call takes no ctx. |
| `health` | bool | true | Contribute a readiness/startup indicator (`rabbitmq-consumer:<name>`, probe = `(*Consumer).Ping`). |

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

### 3.3 Consumer identity

| Key | Type | Default | Behavior |
|---|---|---|---|
| `topics` | list | — | **Required** (at least one); the queues to consume. There is no `group`: the queue is the consumer group. |

## 4. Governance and observability

- The service label is `rabbitmq:<vhost>` when `vhost` is set, otherwise
  `rabbitmq:<url redacted by RedactURL>`. All consumer instances over the same
  label share limiter/breaker state.
- Each delivery declares the operation (`messaging.system=rabbitmq`,
  `messaging.operation=process`, queue as detail) and runs under the inbound
  handle, which emits the span, duration metrics, active-request gauge and the
  access log.
- The access log tag is `rabbitmq.access`.
- A custom Driver sets `Observe` on `DefaultDriver` to replace the
  direction-scoped OTel observer; otherwise the starter creates one for the
  `go-spring.org/starter-rabbitmq/consumer` scope.

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---|---|---|
| Boot fails `failed to open probe channel` | Unreachable broker, bad auth/TLS, wrong vhost | Fix connectivity or credentials; the probe runs only with `ping=true`. |
| TLS handshake uses default roots / `tls.*` has no effect | `amqps://` used with `tls.enabled=false` | Set `tls.enabled=true` to load the custom TLS configuration. |
| Messages spin/redeliver rapidly | Handler always fails | Requeue is intentional; bound poison messages with `messaging.Retry` / `messaging.DeadLetter` inside the handler. |
| Governance refusals keep delaying | Admission refuses the delivery | Tune limits; the consumer waits then requeues rather than dropping. |
| No traces/metrics | `starter-otel` not imported | The inbound handle and connection-state counter ride the OTel globals. |
| Consumer stops consuming after a broker restart | Historical issue; a closed connection/delivery stream now triggers automatic recovery | Look for `rabbitmq consumer connection lost; recovering` / `rabbitmq consumer reconnected` in the log; the consumer redeclares and resubscribes, and the health probe returns UP. |

## 6. Design Notes

- Each instance registers a health indicator by default (`health=true`): name
  `rabbitmq-consumer:<name>`, probe over `(*Consumer).Ping` (open+close a
  channel, bounded by the caller's ctx), readiness + startup groups via the
  collector default (never liveness).
- `Conn()` returns the current raw connection for AMQP features outside the
  abstraction; a reconnect swaps it for a fresh pointer, so do not hold the old
  value across a drop.
- Recovery retries at a fixed 1s interval with no new config key and no retry
  cap, until it succeeds or Stop/ctx cancels; recovery redeclares the queues
  with the same declaration arguments (`durable=false`, etc.).
- A custom `Driver` replaces only consumer connection assembly; governance stays
  one step up, in the Consumer bean.
