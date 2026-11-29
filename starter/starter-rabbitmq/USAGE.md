# starter-rabbitmq Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`config.go`, `starter.go`, `messaging.go`, `publisher.go`, `driver.go`)
and the runnable [example/](example/) / [example-otel/](example-otel/). **AMQP 0-9-1 semantics
(exchanges, routing keys, queue durability, publisher confirms, heartbeats) are
[RabbitMQ's own documentation](https://www.rabbitmq.com/docs)** — everything below is
go-spring's increment.

**Activation**: the module registers under `gs.OnProperty("spring.messaging")` [starter.go:34]
— a prefix check, so any `spring.messaging` property activates it. Multi-instance only:
every `spring.messaging.<name>` entry whose `backend` is `rabbitmq` is one instance and yields
one named `*amqp.Connection` bean. There is no
`__default__` singleton.

---

## 1. Complete worked project

A service with one publisher and one competing-consumer pair via the messaging driver, plus
the raw connection for AMQP features the driver does not model. File tree:

```
demo/
├── go.mod
├── main.go
├── messaging_app.go
└── conf/
    └── app.properties
```

**go.mod** (deps that matter):

```
require (
    github.com/rabbitmq/amqp091-go  v1.10.0
    go-spring.org/spring             v1.3.x
    go-spring.org/starter-rabbitmq   latest
    go-spring.org/starter-actuator   latest   // optional: probes + /metrics
    go-spring.org/starter-otel       latest   // optional: real trace/metric export
)
```

**main.go**:

```go
package main

import (
    _ "demo/messaging_app" // app wiring lives here

    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-otel"
    _ "go-spring.org/starter-rabbitmq"
)

func main() { gs.Run() }
```

**messaging_app.go** — publisher + consumer via the driver, plus one declared+observed raw publish:

```go
package messaging_app

import (
    "context"

    amqp "github.com/rabbitmq/amqp091-go"
    "go-spring.org/cloud/messaging"
    "go-spring.org/log"
    "go-spring.org/spring/gs"

    StarterRabbitMQ "go-spring.org/starter-rabbitmq"
)

type App struct {
    Conn *amqp.Connection `autowire:"demo"`
}

func init() {
    // Export the app as a Rooter so the container instantiates it in prod even
    // though nothing else injects it (gs wires only root-reachable beans).
    gs.Provide(&App{}).Export(gs.As[gs.Rooter]())

    // The driver adapts the connection to the broker-neutral messaging.Driver.
    // App code then depends only on messaging.Publisher / messaging.Subscriber.
    gs.Provide(StarterRabbitMQ.NewDriver, gs.TagArg("demo"))
}

// Init runs after injection (gs.Rooter): start the competing consumers.
func (a *App) Init(ctx context.Context) error {
    // Driver-provided publisher: trace context + instrumentation ride automatically.
    b := StarterRabbitMQ.NewDriver(a.Conn, nil)
    pub, err := b.NewPublisher(ctx, "orders.created")
    if err != nil { return err }
    if err := pub.Publish(ctx, &messaging.Message{
        Key: "order-42", Payload: []byte(`{"id":42}`),
        Headers: map[string]string{"origin": "demo"},
    }); err != nil { return err }

    // Competing consumers: two subscribers on the same queue share deliveries.
    for i := 0; i < 2; i++ {
        sub, err := b.NewSubscriber(ctx, "orders.created", "")
        if err != nil { return err }
        if err := sub.Subscribe(ctx, handle); err != nil { return err }
    }

    // Raw path escape hatch: exchange routing on your own channel. No
    // declaration, governance or observation applies here (see §2.4).
    ch, err := a.Conn.Channel()
    if err != nil { return err }
    defer ch.Close()
    if err := ch.ExchangeDeclare("logs", "direct", false, true, false, false, nil); err != nil {
        return err
    }
    return ch.PublishWithContext(ctx, "logs", "info", false, false,
        amqp.Publishing{Body: []byte("routed"), ContentType: "text/plain"})
}

func handle(ctx context.Context, msg *messaging.Message) error {
    log.Info(ctx, log.TagAppDef, "got message", log.String("key", msg.Key), log.Any("headers", msg.Headers), log.String("body", msg.Payload))
    return nil // returning an error → Nack(requeue), see §2.3
}
```

**conf/app.properties** — the complete, commented surface:

```properties
spring.messaging.demo.backend=rabbitmq

# --- rabbitmq (two named instances would be spring.messaging.<b>.* etc.) -------
spring.messaging.demo.url=amqp://guest:guest@127.0.0.1:5672/
spring.messaging.demo.vhost=
spring.messaging.demo.heartbeat=10s

# TLS (off by default; amqps:// URL also enables it implicitly):
#spring.messaging.demo.tls.enabled=true
#spring.messaging.demo.tls.ca-file=/etc/ssl/rabbit-ca.pem
#spring.messaging.demo.tls.cert-file=/etc/ssl/rabbit-client.pem
#spring.messaging.demo.tls.key-file=/etc/ssl/rabbit-client.key
#spring.messaging.demo.tls.server-name=rabbit.example.com
#spring.messaging.demo.tls.insecure-skip-verify=false

# --- actuator + otel (same keys as example-otel/conf/app.properties) ---------
spring.actuator.addr=:9370
spring.observability.enable=true
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.trace.insecure=true
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=0
```

**Broker startup** (same image as the examples' docker-compose.yml):

```bash
docker run -d --name demo-rabbit -p 127.0.0.1:5672:5672 -p 127.0.0.1:15672:15672 rabbitmq:3-management
# or: cd starter-rabbitmq/example && docker compose up -d
```

**Verify** (example's `-manual` mode serves `/publish` and `/consume` on :9090):

```bash
cd starter-rabbitmq/example && ./check.sh        # full smoke: default + direct exchange,
                                                  # QoS+manual ack
# or interactively: docker compose up -d && sleep 10
go run . -manual
curl http://127.0.0.1:9090/publish    # OK
curl http://127.0.0.1:9090/consume    # value
```

---

## 2. Assembly & timing

### 2.1 Bean lifecycle timeline

```
import starter-rabbitmq
  └─ gs.Module(gs.OnProperty("spring.messaging")) registers a group            [starter.go:34]
        │
gs.Run()
  ├─ bind: conf.BindByBackend over spring.messaging.publisher|consumer → one Config
  │   per entry; Provide newPublisher / newConsumer named after the entry   [starter.go:54,72]
  ├─ per direction bean:
  │   ├─ optional Driver bean (none → bundled DefaultDriver)                 [starter.go:48-51]
  │   ├─ Driver.CreateConn = DefaultDriver.Dial: TLS build + amqp.Dial/DialConfig —
  │   │   the TCP + AMQP handshake is synchronous, so a bad URL / wrong credentials /
  │   │   TLS mismatch fail the boot, not the first publish                  [driver.go:76-110]
  │   ├─ the same Dial bridges NotifyClose/NotifyBlocked into go-spring's log and the
  │   │   connection metric (the goroutines exit when amqp091 closes the channels)
  │   └─ then the probe (when ping=true): a channel is opened and closed to confirm the
  │       AMQP layer; failure closes the connection and fails the boot
  ├─ ready: the raw connection is reachable as Publisher.Conn / Consumer.Conn
  └─ SIGTERM: Publisher.Close / Consumer.Stop → conn.Close(), which also
      drains the notifier goroutines                              [publisher.go:121, consumer.go:182]
```

### 2.2 Both edges are governed

The direction beans build their governance from the injected `*governance.Runtime` (`center`):

- **Outbound chain** for publishes, built by the Publisher: observe outermost, resilience
  (rate limit / breaker) inside, fault innermost, over the raw adapter. The picker is nil —
  RabbitMQ owns addressing — so no load-balancing stage is composed [publisher.go:65-84].
- **Inbound handle** for deliveries, built by the Consumer: observe → admission (rate limit /
  bulkhead / fault) → handler [consumer.go:68-95].

```
Publish:  driver Publish → chain (observe → rate limit/breaker → fault) → raw publish
Consume:  delivery → inbound (observe → admission → fault) → handler
```

`center` is required (a successfully started app never holds a nil one), so both handles always
exist; whether a rule fires is decided by the pushed governance document, not by the starter.

**What is NOT guarded**: raw `ch.PublishWithContext` / `ch.Get`, queue/exchange declares and
acks — anything done straight on the connection bypasses both edges.

### 2.3 One publish and one consume, layer by layer (driver path)

Publish [publisher.go:108-121]:

1. Envelope → `amqp.Publishing`: `Body` ← Payload, `Headers` ← string headers
   (toAMQPTable, nil when empty), `MessageId` ← the envelope's `message-id`, and
   `Key` ← the reserved `x-msg-key` header. MessageId is the unique message id,
   not the ordering key.
2. If `traffic.IsLoadTest(ctx, prop)`, the marker is stamped into AMQP header `x-traffic`
   so the consumer recognises synthetic load.
3. The driver's guarded publisher declares the publish's identity
   (`chain.Operation`, see publisher.go) and runs the call through `chain.Run`. The
   executor is the single emitter: it opens the "publish" span, injects the W3C
   trace context into `pub.Headers` (via the raw adapter, from the attempt ctx, so
   the traceparent carries the span), records
   `messaging.client.operation.duration` and the per-attempt
   `messaging.client.attempt.duration`, and writes the access log.
4. `PublishWithContext` to the default exchange (`""`) with the queue name as routing
   key; the observer records the outcome.

Consume [consumer.go:131-171]:

1. Handler wrapped in `messaging.Recover` — a panic becomes a normal error path
   instead of unwinding into the SDK goroutine.
2. `Consume(autoAck=false)`; a background loop ranges the delivery channel.
3. Per delivery: the upstream W3C trace is extracted from the delivery headers
   (`extractW3C`), the consume's identity is declared, and the message runs through the
   consumer's inbound handle (`Consumer.inb`) — observe → admission → handler — so the
   "consume" span, metrics and access log come from the declaration. The load-test marker
   is re-read from the AMQP headers and re-entered into the same ctx.
4. `fromDelivery` maps back: `Key` ← the reserved `x-msg-key` header,
   string-valued headers only, `Timestamp` ← delivery timestamp.
5. Handler error → error log + `Nack(multiple=false, requeue=true)` (broker redelivers);
   a governance **refusal** → Warn log, a bounded wait (`RetryAfter` when known), then the
   same requeue — the wait leaves the message unacked and avoids a requeue hot loop;
   success → `Ack(false)`. A failed ack/nack is logged as WARN (redelivery risk).

### 2.4 The raw path is the escape hatch

Anything you drive on the raw `*amqp.Connection` — `ch.PublishWithContext`, `ch.Get`,
exchanges, binds, QoS, manual acks — is **not** declared, governed or instrumented. That is
the escape hatch for AMQP features the messaging abstraction does not model. There is no
second, manual tracing entry point: use the Driver for governed, observed traffic.

---

## 3. Per-key behavior reference

All keys live under `spring.messaging.<name>.*`. Five own value tags
(config.go:28-55) plus `driver` and the shared security (6) block = 12; 1 required
(`url`).

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|------------------------|------------------------------|
| `backend` | string | — | **Required**; must be `rabbitmq`. Selects the implementation. | — |
| `url` | string | — | **Required** (`expr:"$ != ''"`, config.go:33). `amqp://` or `amqps://`; the `amqps://` scheme alone forces the TLS-config dial path [driver.go:69-72]. | Empty → bind error; wrong credentials/TLS → **boot fails** (synchronous dial). |
| `vhost` | string | "" | Overrides the vhost parsed from the URL by being passed into `amqp.Config` [driver.go:72-76]. Also part of the observer's service label. | Conflict between URL and vhost → AMQP handshake error at boot. |
| `heartbeat` | duration | 10s | `>0` (or TLS, or vhost set) switches `amqp.Dial` → `amqp.DialConfig` with `Heartbeat` [driver.go:72-80]. `0` = URL/server default. ⚠ With the plain-`Dial` branch (no TLS/vhost), a non-default heartbeat key silently forces the DialConfig branch — value still applies. | Too low → false connection drops under load; 0 → server default may outlive TCP idle timeouts. |
| `ping` | bool | false | Opt-in startup probe: a channel is opened and closed to confirm the AMQP layer is usable [starter.go:148-158]. | true → a TCP-connected but AMQP-broken endpoint aborts boot; false → surfaces on first channel/publish. |
| `tls.enabled` | bool | false | With `amqps://` implicitly, or explicitly, routes the built `*tls.Config` into the dial [driver.go:69-79]. | Plain `amqp://` + `tls.enabled=true` → TLS on a cleartext port → dial error at boot. |
| `tls.ca-file` / `cert-file` / `key-file` | string | "" | Custom CA / mTLS pair, loaded by the shared `security` block (uniform keys across starters, config.go:44-48). | Missing files → boot fails in TLS build [driver.go:64-68]. |
| `tls.server-name` | string | "" | SNI/verification name override. | Mismatch → x509 hostname error at boot. |
| `tls.insecure-skip-verify` | bool | false | Skips cert verification. | true in prod = silent MITM exposure. |
| `timeout` | duration | `""` | Static call timeout for **publishes**, used only when no pushed governance rule names one. | — |
| `connect-timeout` | duration | `""` | Static per-attempt connection-establishment budget for publishes. | — |
| `retry.*` | block | none | Static retry schedule for publishes. Absent = exactly once: publishing is not idempotent. | Declaring it duplicates messages. |

Governance is applied on both edges: a **publish** runs the outbound chain (observe → rate limit/breaker → fault); each **delivery** runs the inbound path (observe → admission → handler). A refused delivery waits (bounded, `RetryAfter` when known) and is then requeued; the wait leaves the message unacked, which also applies backpressure and avoids a requeue hot loop.

The `driver` key names the Driver bean for this entry: unset → assembly is owned by the
optional Driver bean injected by type (§2.1) or the bundled `DefaultDriver` (config.go /
driver.go); set → that bean by name, and naming a missing bean fails startup. When several
Driver beans coexist, an entry selects one by name: `spring.messaging.<name>.driver =
<bean-name>` (unset = the single Driver bean by type). There is no family-wide fallback
bucket; each entry is its own instance.

Reconciled against `grep -rhoE 'value:"[^"]+"'` over the starter: own tags are exactly
`${url}`, `${vhost:=}`, `${heartbeat:=10s}`, `${ping:=false}`, `${tls}`; the
tls.* columns come from the shared cloud block bound through `${tls}`.

---

## 4. Verification & fault drills

### 4.1 Broker-down fail fast

```bash
docker stop demo-rabbit && go run .   # in example/: ./check.sh with broker down
# boot aborts with "failed to dial rabbitmq: ..." (driver.go:86) — not a lazy
# failure on first use; with ping=true the probe channel additionally catches a
# TCP-connected but AMQP-broken endpoint (starter.go:69-76).
```

### 4.2 Governance drill (rules are consulted)

Both edges consult the rules for the rabbitmq service (label `rabbitmq:<vhost>`, colon format;
falls back to `rabbitmq:<url>` when vhost is empty, starter.go:145):

1. driver `Publish` → runs the outbound chain. A rule that rate-limits or
   opens the breaker yields a resilience sentinel and the publish never reaches the channel.
2. Delivered messages → run the inbound handle. A refusal (rate limit / bulkhead / fault) leaves
   the message unacked, waits (bounded, `RetryAfter` when known) and requeues it.
3. Raw `PublishWithContext` / `ch.Get` on your own channel → not governed; use the guarded entry
   points for governed traffic.

### 4.3 Round-trip / message mapping survival

```bash
curl :9090/publish && curl :9090/consume        # body "value" survives
```

Driver-to-driver round trip: `Payload`, string `Headers`, `Key` (via the reserved
`x-msg-key` header) and consume-side `Timestamp` survive. **Drops**: producer-set `msg.Timestamp` is never written
to `amqp.Publishing.Timestamp` [messaging.go:54-70]; non-string header values are dropped on
consume [messaging.go:72-85]; `ContentType`/`DeliveryMode`/priority are not modeled —
driver messages are transient on a non-durable queue, so a broker restart loses them
(see [durability](https://www.rabbitmq.com/docs/durability)).

### 4.4 Observables read-out

The starter **declares**; the observer **emits**. The declared operation's
metric prefix is `messaging.client`, its bounded labels are
`messaging.system=rabbitmq` and `messaging.operation=publish|consume`, and the
(unbounded) topic rides in span attributes and log fields only — never a metric
label.

- Metrics (from the observer): `messaging.client.operation.duration` (whole call,
  retries included), the attempt-level `messaging.client.attempt.duration`,
  `messaging.client.active_requests`, plus `resilience.client.calls` with a
  `status` dimension; the call-level histograms carry `status` too. The declared
  `messaging.destination.name=<queue>` appears on spans/logs, not on these labels.
- Spans: `publish` / `consume` (named by the declared operation), linked across the
  broker by W3C headers.
- Access log: tag `_app_rabbitmq_access` (`log.RegisterAppTag("rabbitmq","access")`);
  failure → Warn, success with a topic → Debug, success without → Info.
- Connection-state counter (starter-local, NOT per-call):
  `messaging.client.connection.state_changes` with `messaging.system=rabbitmq`,
  `state=closed|blocked|unblocked`.
- Verify with example-otel: `docker compose up -d` (rabbitmq + jaeger), `go run .` — it
  self-verifies traces via the Jaeger API :16686 (example-otel/main.go:214-223).

```bash
curl -s :9370/metrics | grep -E 'messaging_client|rabbitmq'
```

### 4.5 Connection lifecycle events

Kill the broker while the app runs: a Warn log `rabbitmq connection closed: code=...
reason=... server=... recover=...` fires [starter.go:91-92]; memory-alarm throttling logs
`connection blocked` / `unblocked` [starter.go:96-101]. There is **no automatic reconnect**
and no health indicator — the process keeps running on a dead connection.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Boot fails: `failed to dial rabbitmq` | broker down / wrong URL / credentials | synchronous dial is fail-fast — fix env or URL (driver.go:86). |
| Boot fails: `failed to open probe channel` | TCP connects but AMQP layer broken (e.g. wrong vhost/permissions) | check vhost permissions for the user (only when `ping=true`; starter.go:69-76). |
| Works at boot, publishes later error; close/blocked Warn logs | broker died mid-run; no auto-reconnect | restart process or implement reconnect on the raw bean; watch the `connection closed` Warn. |
| Consumers get nothing | handler error → Nack(requeue) loop; check `rabbitmq driver handler error on %q` Error log | fix the handler; every error requeues forever — no DLQ (consumer.go:162-166). |
| Messages vanish after broker restart | driver queues are non-durable and messages transient | use the raw connection with durable declares (consumer.go:104; rabbitmq.com/docs/durability). |
| `Key`/headers "lost" between services | other producer wrote real AMQP routing headers / non-string values dropped on consume | headers are string-only in the envelope; Key rides the reserved `x-msg-key` header. |
| No traces/metrics from driver | starter-otel not imported | add it; OTel globals are silent no-ops otherwise (see starter-otel). |
| Expected a guard/sentinel from a publish | no rule matches the service label, or the resolved policy is all-zero | configure a rule source for `rabbitmq:<vhost>`; the chain is wired, rules are what make it act (§4.2). |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 10 (4 own + 6 tls) |
| Required | 1 (`url`) |
| Quickstart external deps | 1 (RabbitMQ) |
| "Watch out" entries | 6 |

Design suspects (for the audit ledger; none fixed since the last audit):

- Driver hardcodes queue declaration (non-durable, non-exclusive) with no config escape
  (consumer.go:104) — broker-restart data loss by default.
- `Key` rides a reserved header rather than AMQP's native routing key; routing is not
  modeled by the driver. `MessageId` carries the envelope's unique `message-id`, never
  the ordering key.
- A failed `Ack/Nack` is WARN-logged (consumer.go:156-167) — check logs if the broker
  redelivers despite successful handlers.
- Producer-set `msg.Timestamp` never reaches `amqp.Publishing.Timestamp` (messaging.go:54-70).
- Non-string AMQP header values silently dropped on consume (messaging.go:72-85).
- Consumer refusal handling holds the delivery unacked for the bounded wait before requeueing;
  a very long queue of refused messages therefore serializes on this loop (backpressure by
  design, but worth knowing when tuning prefetch).
