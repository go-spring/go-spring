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
              └─ Provide(newConsumer, IndexArg name/config/driver/middleware)
                   .Name(name).As[gs.Server]()

newConsumer
  1. bundled DefaultDriver bean, registered unconditionally — the entry's `driver` key selects it or a company bean by name
  2. d.CreateConn: TLS build, amqp.Dial/DialConfig, connection-state bridge
  3. common.Probe when ping=true; a failed probe closes the connection and
     fails boot
  4. build the inbound handle (observe → admission → handler); wrap the single
     application handler with recover + optional middleware

Run  — declare+consume every queue first, then signal readiness, then block
       until ctx is cancelled or Stop is called. QueueDeclare and Consume are
       synchronous, so readiness means the consumers are already subscribed and
       a binding failure fails startup. Run only starts and blocks; the once-guarded cleanup belongs to Stop: cancel the wait, close every channel (ending the delivery
       streams), wait for the loops and close the connection; Stop is therefore
       idempotent and returns the connection close error.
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
| `url` | string | — | **Required**; AMQP URL. Use `amqps://` or `tls.enabled=true` for TLS. |
| `vhost` | string | "" | Overrides the virtual host parsed from the URL. |
| `heartbeat` | duration | `10s` | Connection heartbeat interval; `0` uses the server default. |
| `ping` | bool | false | Startup connectivity check: open and close one channel after the driver returns; failure fails boot. No `ping-timeout` key — the SDK channel call takes no ctx. |
| `health` | bool | true | Contribute a readiness/startup indicator (`rabbitmq-consumer:<name>`, probe = `(*Consumer).Ping`). |

### 3.2 TLS

| Key | Type | Default | Behavior |
|---|---|---|---|
| `tls.enabled` | bool | false | Enable transport encryption. |
| `tls.cert-file` / `tls.key-file` | string | "" | mTLS client certificate pair. |
| `tls.ca-file` | string | "" | CA used to verify the server. |
| `tls.server-name` | string | "" | SNI / verification name. |
| `tls.insecure-skip-verify` | bool | false | Skip verification (never in production). |

### 3.3 Consumer identity

| Key | Type | Default | Behavior |
|---|---|---|---|
| `topics` | list | — | **Required** (at least one); the queues to consume. There is no `group`: the queue is the consumer group. |

## 4. Governance and observability

- The service label is `rabbitmq:<vhost>` when `vhost` is set, otherwise
  `rabbitmq:<url>`. All consumer instances over the same label share
  limiter/breaker state.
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
| Messages spin/redeliver rapidly | Handler always fails | Requeue is intentional; bound poison messages with `messaging.Retry` / `messaging.DeadLetter` inside the handler. |
| Governance refusals keep delaying | Admission refuses the delivery | Tune limits; the consumer waits then requeues rather than dropping. |
| No traces/metrics | `starter-otel` not imported | The inbound handle and connection-state counter ride the OTel globals. |

## 6. Design Notes

- Each instance registers a health indicator by default (`health=true`): name
  `rabbitmq-consumer:<name>`, probe over `(*Consumer).Ping` (open+close a
  channel, bounded by the caller's ctx), readiness + startup groups via the
  collector default (never liveness).
- `Conn` stays exported: the raw connection is available for AMQP features
  outside the abstraction.
- A custom `Driver` replaces only consumer connection assembly; governance stays
  one step up, in the Consumer bean.
