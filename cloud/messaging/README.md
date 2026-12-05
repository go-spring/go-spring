# messaging

[English](README.md) | [中文](README_CN.md)

`messaging` is a broker-neutral publish/subscribe abstraction. The two
directions are modelled separately and never share a bean:

- An **outbound** instance is a `Publisher` bean: send a `Message` to a
  topic chosen per call.
- An **inbound** instance is a `gs.Server` bean (a consumer) that owns the
  subscription loop and delivers every message to the application's single
  `Handler`, tagged with the topic it came from.

Switching broker (NATS, Kafka, Pulsar, RabbitMQ, MQTT, RocketMQ, ...) is a wiring
change, not a business-code rewrite.

## The API

| API | What it does |
| --- | --- |
| `Message{Key, Payload, Headers, Timestamp}` | The broker-neutral envelope. `Payload` is opaque `[]byte` — encoding lives one layer up. `Key` is the optional partition/ordering key. `Headers` carries metadata and doubles as the W3C trace-context carrier (nil-safe `Header`/`SetHeader`). |
| `Publisher` | An outbound bean. `Publish(ctx, topic, msg)` sends to a topic chosen at call time (topic / subject / queue, in the broker's own terms). `Close` releases the producer retopics. |
| `Handler` | `Handle(ctx, topic, msg) error` — one handler serves all subscriptions of a consumer instance; `topic` names the subscription that delivered the message, so the application may dispatch on it. A non-nil return signals delivery failure; how that surfaces (nack, redelivery, log) is broker-specific. |
| Consumer | An inbound bean the broker starter exposes as a `gs.Server`: it subscribes every configured topic and runs the delivery loop. Lifecycle (start, readiness, graceful drain) belongs to the framework, exactly like an HTTP server. |
| `HandlerFunc` | Adapts a plain function to `Handler`. |
| `Middleware` / `Chain` | `func(Handler) Handler`, the same shape as HTTP middleware (`func(http.Handler) http.Handler`). `Chain(m1, m2)(h)` composes outermost-first; `Chain()` is the identity. |
| `Retry(h, RetryPolicy)` | Retries the handler in-process with exponential backoff (`MaxRetries`, `InitialInterval`, `Multiplier`, `MaxInterval`); success on any attempt acks, exhaustion returns the error so the broker takes over. Zero value = one attempt. |
| `DeadLetter(h, dlq, suffix, RetryPolicy)` | After retries are exhausted, publishes to `topic+suffix` (e.g. `"orders"` + `".dlq"`) and acks the original. The copy keeps the original headers plus `x-dlq-error` / `x-dlq-retries` / `x-dlq-key`. If the DLQ publish itself fails, the original error is returned — losing a dead letter is worse than redelivering. |
| `Recover(h)` | Converts a panicking handler into an error so one bad message cannot kill the delivery loop. |
| `Recorder` / `NewRecorder()` | The in-package `Publisher` for tests: records every publish per topic (`Topics`, `Messages`) and delivers nothing. `Fail(err)` makes publishes fail so retry / dead-letter paths can be exercised. It is a publisher stand-in, not a broker — delivery semantics have no representation here. |
| `NewMessageID()` / `HeaderMessageID` | A fresh 32-hex id + the reserved header it goes in. At-least-once delivery makes consumer-side de-duplication a must; key it on this id. Driver publishers auto-stamp it via `EnsureMessageID` when absent. |

Broker starters (`starter-nats`, `starter-kafka`, `starter-pulsar`,
`starter-rabbitmq`, `starter-mqtt`, `starter-rocketmq`) each expose a
`messaging.Publisher` bean per outbound instance and a consumer server per
inbound instance. Each also exposes its raw client bean (`*nats.Conn`,
`*kgo.Client`, ...) as the escape hatch for features this abstraction
deliberately does not model.

## Configuration

```yaml
spring.messaging.publisher.<name>:
  backend: <broker>
  # connection keys + produce tuning

spring.messaging.consumer.<name>:
  backend: <broker>
  # connection keys + group + topics
```

The two directions are independent instances: each builds its own connection.
Declare a publisher when you only send, a consumer when you only receive, or
both (two entries) when a service does both.

## Broker conformance

The abstraction commits only to publish/subscribe over an addressed topic
plus the envelope (payload, headers, key, timestamp). Every other row below is
the driver's own interpretation, documented rather than promised uniformly; a
✗ means the broker cannot express it. `Timestamp` is best-effort: zero means the
broker does not supply one.

| Capability | RocketMQ | RabbitMQ | NATS | Kafka (franz-go) | Pulsar | MQTT |
| --- | --- | --- | --- | --- | --- | --- |
| topic | topic | queue | subject | topic | topic | topic |
| group | consumer group | ignored — the queue is the group | queue group | fixed in client config | shared subscription | shared subscription ($share/…) |
| headers (trace carrier) | ✓ | ✓ string values only | ✓ | ✓ | ✓ | ✓ user properties |
| Key | ✓ | ✓ round-tripped via a reserved header | ✓ round-tripped via a reserved header | ✓ | ✓ | ✓ reserved user property |
| Timestamp | ✓ | ✓ | ✗ | ✓ | ✓ | ✗ |
| handler error | redeliver | nack + requeue | no ack (logged) | uncommitted → redeliver | nack → redeliver | no ack (logged) |
| message-id header | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |

A handler error means "delivery failed" wherever the broker has an ack/nack: no
driver reports success for a message the handler rejected, and none advances a
committed offset past one.

## Usage

### 1. One handler, many topics

```yaml
spring.messaging.publisher.orders.brokers=...
spring.messaging.consumer.billing.backend=kafka
spring.messaging.consumer.billing.brokers=...
spring.messaging.consumer.billing.group=billing
spring.messaging.consumer.billing.topics=orders,payments
```

```go
// The one handler every consumer instance injects by type.
type Handler struct{}

func (Handler) Handle(ctx context.Context, topic string, m *messaging.Message) error {
    switch topic {
    case "orders":
        return handleOrder(ctx, m)
    case "payments":
        return handlePayment(ctx, m)
    }
    return nil
}

// The outbound bean, injected by instance name.
func (s *Service) publish(ctx context.Context) error {
    return s.Pub.Publish(ctx, "orders", &messaging.Message{
        Key:     "order-1",
        Payload: []byte(`{"id":1}`),
    })
}
```

There is deliberately no framework-level router: `topic` is passed straight
through and the application decides what to do with it.

### 2. Idempotent consumption

```go
// Driver publishers already stamp message-id when absent; set it yourself
// only if you own the id:
msg.SetHeader(messaging.HeaderMessageID, messaging.NewMessageID())
// consumer side — at-least-once means the same id may arrive twice:
if seen := store.CheckOnce(m.Header(messaging.HeaderMessageID)); seen {
    return nil // duplicate delivery, ack and move on
}
```

### 3. Retry, dead-letter, panic-guard

```go
handler := messaging.DeadLetter(
    messaging.Recover(handle),
    dlqPublisher,
    ".dlq",
    messaging.RetryPolicy{MaxRetries: 2, InitialInterval: 100 * time.Millisecond},
)
```

Wrap order matters: `Retry(Recover(h), p)` (or `DeadLetter` wrapping
`Recover`, as above) converts a panic to an error once so it is retried
like any other failure. The dead-letter topic is derived per delivery as
`topic + suffix`.

Brokers with native dead-lettering (RabbitMQ DLX, RocketMQ DLQ topics) can be
configured instead — both routes carry the original payload; only the failure
metadata differs.

### 4. Middleware

Consume concerns compose like HTTP middleware. Provide one `messaging.Middleware`
bean; every consumer instance injects it by type and wraps its handler with it —
inside `Recover`, so a panic anywhere in the chain still surfaces as a handler
error. Compose several with `Chain`:

```go
gs.Provide(func() messaging.Middleware {
    return messaging.Chain(logging, idempotent, metrics)
})
```

Ordering is outermost-first: `Chain(a, b)(h)` runs `a` then `b` around `h`.
Providing more than one `Middleware` bean fails the container (a single composed
chain is enough).

## Observability

Instrumentation is built **in each broker starter** — the template is
`starter-nats/observe.go`. What the abstraction requires of a starter stays
broker-neutral in shape, because the envelope's headers are a W3C trace-context
carrier:

- **Trace**: a producer span around each `Publish`, a consumer span around each
  handler call; the trace context is injected into the message headers on
  publish and extracted on consume, so a trace links producer to consumer
  across services.
- **Metrics**: `messaging.operation.total` and `messaging.operation.duration`
  with an exclusive `status` axis (`ok | error`) plus `operation`
  (`publish | consume`) and `messaging.system` (the broker name); a
  `messaging.operation.active` gauge tracks in-flight operations.
- **Log**: one access line per message (`messaging.access` tag) — Warn on
  error, Debug on success.

A driver starter wires this once where it constructs its connection.
`kafka` is deliberately **not** wrapped: its instrumentation is a kgo
client-level hook, so wrapping it would double-count — its hook's metric names,
attributes and log tag are already aligned with the family vocabulary, and must
not be changed back. Handlers' errors pass through unchanged: how a failure
surfaces (nack, redelivery) stays the driver's contract. Without an OTel
provider installed everything is a no-op.

## What the abstraction deliberately does not model

- **No delay / scheduled messages.** Broker support is wildly uneven; compose
  `cloud/scheduling` for broker-independent delayed delivery instead.
- **No batch API.** `Publish` is one message at a time; a caller that has a
  slice publishes in a loop.
- **No schema registry, no typed payloads.** `Payload` is opaque; marshal
  where you publish.
- **No framework router.** `topic` is passed to the one handler; dispatch is
  the application's own code.
- **No Supplier/Function/Consumer sugar layer** — the raw-client escape hatch
  stays one import away.
- Kafka (franz-go) fixes topics/group on the client: one consumer bean = one
  logical consumer; declare multiple consumer entries for many groups.
