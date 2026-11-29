# starter-mqtt Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). Protocol semantics are
[MQTT 5](https://docs.oasis-open.org/mqtt/mqtt/v5.0/mqtt-v5.0.html); the client API is
[paho.golang/autopaho](https://github.com/eclipse/paho.golang). Everything below is
go-spring's increment. Honest note: there is no `example-otel` in this starter; the
observability claims are source-verified, not smoke-verified end-to-end.

**Activation**: any `spring.messaging.*` property — the module is
`gs.Module(gs.OnProperty("spring.messaging"))`, a prefix check. Each `spring.messaging.<name>` entry whose `backend` is `mqtt` is an instance and creates one
`*StarterMQTT.Client` bean named `<name>` via `conf.BindByBackend`. The same name also carries the broker-neutral `messaging.Driver` bean.

---

## 1. Complete worked project

A service that publishes and consumes through the broker-neutral `messaging.Driver`.

```
demo/
├── go.mod
├── main.go
├── service.go
└── conf/
    └── app.properties
```

**go.mod** (deps that matter):

```
require (
    go-spring.org/spring           v1.3.x
    go-spring.org/starter-mqtt     latest
    go-spring.org/starter-actuator latest   // optional: probes + /metrics
    go-spring.org/starter-otel     latest   // optional: real trace/metric export
)
```

**main.go**:

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "demo/service"

    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-mqtt"
    _ "go-spring.org/starter-otel"
)

func main() { gs.Run() }
```

**service.go** — inject the auto-registered Driver:

```go
package service

import (
    "context"

    "go-spring.org/cloud/messaging"
    "go-spring.org/spring/gs"
)

type Service struct {
    // The starter registers this under the config entry's name.
    Driver messaging.Driver `autowire:"a"`
}

func init() {
    gs.Provide(func(s *Service) gs.Runner {
        return func(ctx context.Context) error {
            pub, err := s.Driver.NewPublisher(ctx, "sensors/temp")
            if err != nil {
                return err
            }
            defer pub.Close()
            if err := pub.Publish(ctx, &messaging.Message{
                Key:     "sensor-1",
                Payload: []byte("21.5"),
            }); err != nil {
                return err
            }

            sub, err := s.Driver.NewSubscriber(ctx, "sensors/temp", "")
            if err != nil {
                return err
            }
            defer sub.Close()
            return sub.Subscribe(ctx, func(ctx context.Context, m *messaging.Message) error {
                // m.Key == "sensor-1"; headers carry message-id and trace context.
                return nil
            })
        }
    })
}
```

**conf/app.properties**:

```properties
spring.messaging.a.backend=mqtt

spring.messaging.a.broker=tcp://127.0.0.1:1883
spring.messaging.a.client-id=demo-publisher

# MQTTS: switch broker to ssl://host:8883 and enable the tls group:
# spring.messaging.a.tls.enabled=true
# spring.messaging.a.tls.ca-file=/etc/mqtt/ca.pem
# spring.messaging.a.tls.cert-file=/etc/mqtt/client-cert.pem
# spring.messaging.a.tls.key-file=/etc/mqtt/client-key.pem

spring.actuator.addr=:9370
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=0
```

**Verify** (broker per the [example's docker-compose.yml](example/docker-compose.yml)):

```bash
docker compose -f example/docker-compose.yml up -d
go run .
curl -s :9370/metrics | grep -E 'messaging_client'
grep _app_mqtt_access app.log | tail -2
cd example && ./check.sh
```

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-mqtt
  └─ gs.Module(OnProperty("spring.messaging.publisher|consumer")) fires per direction
        └─ conf.BindByBackend("${spring.messaging.publisher|consumer}", "mqtt")
             → one PublisherConfig / ConsumerConfig per <name> entry
              └─ Provide(newPublisher).Name(<name>).Destroy((*Publisher).Close)
              └─ Provide(newConsumer).Name(<name>) (gs.Server)

gs.Run()
  ├─ ctor newPublisher / newConsumer:
  │    1. Driver bean injection — a company Driver bean when present, else DefaultDriver
  │    2. Driver.CreatePublisher / CreateConsumer:
  │       - parses the broker URL, builds the autopaho.ClientConfig
  │         (client id, credentials, clean start, keep-alive, connect timeout, TLS)
  │       - installs the direction's callbacks: the consumer's delivery router and
  │         reconnect restore; the publisher installs none
  │       - starts autopaho.NewConnection (asynchronous, auto-reconnecting)
  │    3. AwaitConnection, bounded by connect-timeout: an unreachable broker, bad
  │       credentials or TLS mismatch abort the boot; a failed connect disconnects
  ├─ the direction bean attaches its own executor / inbound handle and (consumer) subscription registry
  └─ SIGTERM → Publisher.Close / ConsumerConn.Close: Disconnect with a 1s grace
```

There is no separate `Init` phase. Note that autopaho keeps reconnecting in the
background; the constructor's await only decides whether the **first** connection
succeeds.

### 2.2 The guard/wrap mechanism

autopaho ships no reject-capable middleware, so there is no transparent client wrapper.
The seam is the direction bean's own governance, driven at the call site:

```
direction bean keeps its own executor and traffic convention:
  p.exec = runtime.ExecutorFor("mqtt", "mqtt:<broker>", nil, c.Governance)
  p.prop = runtime.Traffic

driver publish → PublishChain(EnsureID → LoadTest → govern → publishMessage)
  govern declares operation("send", topic) and runs chain.Run(ctx, exec, op, publishMessage)
  publishMessage = inject W3C + traffic marker into User Properties → cm.Publish(ctx, pub)
```

Wrap order (outer→inner): **fault injection → resilience observe (reads the declared
operation off the ctx and emits the span, the call-level and attempt-level duration
histograms, and the access log) → resilience policy (limiter/breaker/retry) → autopaho
Publish**. The service label is `mqtt:<broker-url>` — per broker, not per topic.

**What is NOT guarded**: none. The raw `*autopaho.ConnectionManager` is
package-private; the messaging Publisher/Subscriber are the only entries.

### 2.3 One publish and one consume, layer by layer

**Driver publish** `pub.Publish(ctx, &messaging.Message{...})`:

1. `messaging.EnsureMessageID` stamps `message-id` when absent.
2. Headers become user properties; `Key` becomes the reserved `x-msg-key` property.
3. The operation is declared (`messaging.system`, `messaging.operation`, topic in
   Detail) and run under the publisher's resilience executor.
4. The send injects the attempt's W3C trace context and the load-test marker into the
   user properties, then calls `ConnectionManager.Publish` at QoS 1.
5. On rejection (rate limit / open circuit) a resilience sentinel returns and the
   publish is never invoked.

**Driver consume** — `sub.Subscribe(ctx, handler)`:

1. `handler` is wrapped in `messaging.Recover` (panic → error) and runs through the
   consumer's inbound handle: observe → admission (rate limit / bulkhead / fault) →
   handler.
2. The consumer installs its single delivery callback on the client; subscribing a
   topic for the first time issues SUBSCRIBE (QoS 1) and records it in the client's
   registry. A non-empty `group` subscribes to `$share/<group>/<topic>`; the
   registry is keyed by the delivered topic.
3. On every reconnect, every live topic is re-subscribed (autopaho reconnects
   underneath; session state may not survive).
4. Per delivery, the router extracts the W3C trace context and the traffic marker from
   user properties, builds the envelope (headers, `Key` lifted from `x-msg-key`;
   `Timestamp` stays zero — MQTT has no publish-time property), and runs the handler
   under the consume operation.
5. Handler error → logged; MQTT has no application-level ack/nack, so there is no
   redelivery.
6. `sub.Close()` removes the handler; the last one on a topic unsubscribes.

The driver is fixed at QoS 1 (`defaultQoS`) and `retained=false` on publish; retained
messages, custom QoS and wildcard subscriptions are not modelled.

---

## 3. Per-key behavior reference

All keys live under `spring.messaging.<name>.`; each entry's `backend` selects the
implementation, and `conf.BindByBackend` claims only the matching entries.

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `backend` | string | — | **Required**; must be `mqtt`. Selects the implementation. | — |
| `driver` | string | `?` | Names the `Driver` bean assembling this instance. `?` = inject the single `Driver` bean by type; a name must exist. | Naming a missing bean → startup failure. |
| `broker` | string | — | **Required** (`expr:"$ != ''"`), e.g. `tcp://host:1883`, `ssl://` for MQTTS. Also becomes the resilience service label `mqtt:<broker>`. | Missing → bind error naming the instance. |
| `client-id` | string | "" | Presented to the broker; empty = library-generated. ⚠ Brokers reject two live connections with the same client-id — scale replicas need distinct ids. | Duplicate ids → connect loop / kicked connections at runtime, not at boot. |
| `username` / `password` | string | "" | Broker auth. | Wrong → fail-fast connect error at boot. |
| `clean-session` | bool | true | Clean Start on the first connection: discard the broker's existing session state. `false` + stable client-id gives queued-offline-message semantics. | See [MQTT 5 spec §3.1](https://docs.oasis-open.org/mqtt/mqtt/v5.0/mqtt-v5.0.html). |
| `keep-alive` | duration | 30s | PING interval. | Too long → slow dead-peer detection. |
| `connect-timeout` | duration | 10s | Bounds the boot-time AwaitConnection; `0` disables the timeout. | 0 + dead broker → boot waits until the context ends. |
| `tls.enabled` | bool | false | Enables `security` client TLS; pair with an `ssl://` broker URL. | Plaintext broker + tls on → connect failure at boot. |
| `tls.ca-file` / `cert-file` / `key-file` | string | — | CA / mutual-TLS client material, `BuildClient()` at client creation. | Partial config → Build error at boot. |
| `tls.server-name` / `insecure-skip-verify` | string/bool | — | SNI override / skip verification. | — |
| `governance.timeout` | duration | 0 | Static call timeout for publishes, used only when no pushed rule names one. | — |
| `governance.connect-timeout` | duration | 0 | Static per-attempt connection-establishment budget for publishes. | — |
| `governance.retry.*` | block | none | Static retry schedule for publishes. Absent = exactly once: a publish is not idempotent. | Declaring it duplicates messages. |

Keys: 8 flat keys (incl. `driver`) + the `tls` group (6 sub-keys) + the `governance`
group (timeout / connect-timeout / retry.\*). **1 required key** (`broker`). There is
no will configuration.

---

## 4. Verification & fault drills

### 4.1 Boot fail-fast (broker down)

```bash
docker stop <mosquitto> || true
go run .    # exits with "mqtt: connect failed: ..."
docker start <mosquitto> && go run .   # boots
```

### 4.2 Guarded vs unguarded path

Configure a breaker/limiter policy for service `mqtt:tcp://127.0.0.1:1883`:

```yaml
spring:
  governance:
    driver: default
    resilience:
      mqtt:tcp://127.0.0.1:1883:
        rateLimiter: { limit: 1, period: 1s }
```

Hammer the driver `Publish` → rejections surface as resilience sentinel errors.
Policies hot-reload without restart (governance center).

### 4.3 Message round-trip incl. driver mapping survival

Publish an envelope with `Key`/`Headers` set through the driver publisher and consume
with the driver subscriber. On MQTT 5, **Payload, Key and Headers survive** (Key via
`x-msg-key`, headers via user properties); `Timestamp` arrives zero — MQTT has no
publish-time property. Trace context rides the same user properties, so producer and
consumer spans link.

### 4.4 Observability reads

- Access log: tag `_app_mqtt_access`. One record per guarded call:
  `messaging.system=mqtt`, `messaging.operation=publish|consume`,
  `messaging.destination.name=<topic>`, `status=<ok|error>`,
  `resilience.error_type=...` when protection refused, `duration_ms=...`.
- Metrics, all under `messaging.client.*`: the call-level `operation.duration`
  histogram, the attempt-level `attempt.duration` histogram, the `active_requests`
  in-flight gauge, plus `resilience.client.calls`. The topic never labels a metric.
- Connection-state counter: `messaging.client.connection.state_changes`
  (`messaging.system=mqtt`, `state=connected|lost|connect_error`), driven by
  autopaho's callbacks.
- Spans: publish and consume each open a span. MQTT 5 user properties carry the W3C
  context, so the two sides are **one trace**. All signals are silent no-ops without
  starter-otel's OTel globals.
- Lifecycle logs (tag `_app_def`): connected (Info), connection lost / connect failed
  (Warn).

```bash
curl -s :9370/metrics | grep -E 'messaging_client_(operation_duration|attempt_duration|active_requests|connection_state_changes)'
```

### 4.5 Graceful shutdown

`SIGTERM` → `Client.Close()` → `Disconnect` with a 1s grace. autopaho stops its
reconnect loop; no will message is configured.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Boot fails "mqtt: connect failed: ..." | Broker unreachable / wrong credentials / TLS mismatch | The constructor awaits the first connection; fix connectivity or config. |
| Boot hangs (no error) | `connect-timeout=0` with a black-holed address | Keep a finite timeout; 0 disables it. |
| Reconnect storm / client kicked | Duplicate `client-id` across replicas | Assign distinct ids (broker enforces uniqueness). |
| No traces/metrics/access records | starter-otel not imported | The resilience layer emits from the declared operation. |
| Handler errors vanish | Driver logs them and moves on — MQTT has no app-level nack | Handle retries inside the handler. |
| TLS keys seem ignored | Broker URL still `tcp://` | Use `ssl://` with `tls.enabled`. |

---

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 14 (8 flat + tls 6) |
| Required | 1 (`broker`) |
| Quickstart external deps | 1 (MQTT broker — mosquitto via docker compose) |
| "Watch out" entries | 6 |

Design suspects (audit ledger):

- Driver handler errors are only logged; MQTT has no application-level nack, so
  redelivery is not expressible.
- Governance is the messaging Driver path; the raw connection manager is
  package-private, so there is no ungoverned entry point.
- No health indicator bean — deliberately: the starter keeps messaging semantics only.
- `schema.json` follows the entry shape (`spring.messaging.<name>`) and carries the tls
  sub-keys.
