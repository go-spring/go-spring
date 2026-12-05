# starter-rocketmq Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `config.go`, `publisher.go`, `consumer.go`, `messaging.go`,
`driver.go`) and the runnable [example/](example/) / [example-otel/](example-otel/) — file:line
spot-checks in brackets below. **RocketMQ semantics (topics, consumer groups, tags, retry,
clustering vs broadcasting) are [rocketmq-client-go's documentation](https://github.com/apache/rocketmq-client-go)
and [RocketMQ's own docs](https://rocketmq.apache.org/docs/)** — everything below is go-spring's
increment. The client library is `github.com/apache/rocketmq-client-go/v2` (the remoting client,
not the 5.x gRPC `rocketmq-clients`).

**Activation**: any `spring.messaging.publisher` / `spring.messaging.consumer` property (one
`OnProperty` module per direction [starter.go:45,63]). Every entry whose `backend` is `rocketmq`
becomes one bean named after its entry — a `messaging.Publisher` for a publisher entry, a
`gs.Server` for a consumer entry. The raw producer / push consumer behind it is owned by that bean.

---

## 1. Complete worked project

A service that produces and consumes through the driver (broker-neutral envelopes), with raw-SDK
escape hatch, actuator and OTel. File tree:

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
    github.com/apache/rocketmq-client-go/v2 v2.1.2
    go-spring.org/spring             v1.3.x
    go-spring.org/starter-rocketmq   latest
    go-spring.org/starter-actuator   latest   // optional: /metrics mount
    go-spring.org/starter-otel       latest   // optional: real trace/metric export
)
```

**main.go**:

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-otel"
    _ "demo/service"
)

func main() { gs.Run() }
```

**service.go** — driver path for the business messages, guarded raw path for one critical send:

```go
package service

import (
    "context"

    "go-spring.org/cloud/messaging"
    "go-spring.org/log"
    "go-spring.org/spring/gs"
)

// Handler is the single messaging.Handler bean: every consumer instance
// delivers to it and tags each message with the topic it came from.
type Handler struct{}

func (Handler) Handle(ctx context.Context, topic string, m *messaging.Message) error {
    log.Info(ctx, "order received", log.String("topic", topic), log.String("key", m.Key))
    return nil // nil = ConsumeSuccess; error = ConsumeRetryLater (broker redelivers)
}

func init() { gs.Provide(&Handler{}).Export(gs.As[messaging.Handler]()) }

// Service publishes through the messaging.Publisher bean named "b".
type Service struct {
    Pub messaging.Publisher `autowire:"b"`
}

func init() {
    gs.Provide(func(s *Service) (gs.Runner, error) {
        return func(ctx context.Context) {
            err := s.Pub.Publish(ctx, "hello", &messaging.Message{
                Key:     "order-42",
                Payload: []byte(`{"id":42}`),
                Headers: map[string]string{"from": "demo"},
            })
            if err != nil {
                log.Error(ctx, log.TagAppDef, err, "publish failed")
            }
        }, nil
    })
}
```

**conf/app.properties**:

```properties
# --- outbound: publisher bean "b" ------------------------------------------
spring.messaging.publisher.b.backend=rocketmq
spring.messaging.publisher.b.name-servers=127.0.0.1:9876
spring.messaging.publisher.b.ping=true          # TCP probe of the name server at boot

# --- inbound: consumer bean "a" --------------------------------------------
spring.messaging.consumer.a.backend=rocketmq
spring.messaging.consumer.a.name-servers=127.0.0.1:9876
spring.messaging.consumer.a.group=order-workers
spring.messaging.consumer.a.topics=hello

# spring.messaging.publisher.b.access-key=...     # ACL: must pair with secret-key
# spring.messaging.publisher.b.secret-key=...

# --- actuator + otel -------------------------------------------------------
spring.actuator.addr=:9370
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.trace.insecure=true
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=9464

# --- governance (rate limit / breaker for rocketmq:127.0.0.1:9876) ---------
# (the file source is wired in source.go; no property key)
```

**Start RocketMQ** (copy [example/docker-compose.yml](example/docker-compose.yml) +
[example/broker.conf](example/broker.conf); the `brokerIP1=127.0.0.1` + `listenPort=10911`
advertise pair and `autoCreateTopicEnable=true` matter for host-side clients):

```bash
docker compose -p gs-rocketmq-demo up -d        # namesrv :9876 + broker :10911
docker exec rmqbroker sh mqadmin updateTopic -n namesrv:9876 -c DefaultCluster -t hello
go run .
```

⚠ A push consumer's Subscribe queries topic route info eagerly and fails on a missing topic, and
`autoCreateTopicEnable` only kicks in on the first *produce* — create the topic before the app
starts (this is why [example/check.sh](example/check.sh) gates on `mqadmin topicList` visibility).

**Verify**:

```bash
grep _app_rocketmq_access app.log | tail -2   # driver publish/consume records
curl -s :9464/metrics | grep messaging.client # declared-operation metrics (call + attempt)
curl -s :9370/healthz
```

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-rocketmq
  └─ gs.Module(OnProperty("spring.messaging.publisher|consumer")) fires per direction
        └─ conf.BindByBackend("${spring.messaging.publisher|consumer}", "rocketmq")
             → one PublisherConfig / ConsumerConfig per <name> entry       [starter.go:45-78]
              └─ Provide(newPublisher|newConsumer).Name(<name>)
                   .Destroy((*Publisher).Close) / gs.Server Stop           [starter.go]

gs.Run()
  ├─ ctor newPublisher / newConsumer:
  │    1. Driver.CreateProducer / CreatePushConsumer — the optional Driver bean
  │       (selected per entry by ${...driver}: unset = inject the single Driver
  │       bean by type; set = by bean name — naming a missing bean fails startup),
  │       or the bundled DefaultDriver when none is provided. It pair-checks
  │       access-key/secret-key (one-sided → boot error), runs the opt-in Ping
  │       probe (TCP dial, first reachable addr wins, 3s per address) and
  │       returns the SDK object: producer STARTED, push consumer created but
  │       unstarted.                                                  [driver.go]
  │    2. The direction bean attaches its head: the publisher wraps the producer
  │       in the governance executor (ExecutorFor over the injected
  │       *governance.Runtime); the consumer builds the inbound handle over the
  │       same service label.
  ├─ SIGTERM → Publisher.Close = chain Release(true) → producer.Shutdown();
  │  Consumer.Stop → push consumer.Shutdown()                            [publisher.go, consumer.go]
```

Notes verified in source:

- The probe is a TCP dial, **not** a broker round trip — it catches wrong addresses, not ACL or
  credential errors (probe loop stops at the first success).
- The producer and push consumer are owned by their direction bean; there is no shared wrapper
  registry and no `Close` race to guard against.
- The push consumer subscribes every configured topic in `Run` and starts after the application
  signals readiness.
- There is **no health.Indicator** (family-wide decision; see the README's Health section).

### 2.2 The guard — exact wrap order and what is NOT guarded

The resilience executor attached by the Publisher is driven
through **one seam**, and each call DECLARES its operation before entering it —
the starter declares, the resilience layer emits:

```
GovernedProducer.SendSync(ctx, msg)                       [publisher.go]
  ├─ operation("send", msg.Topic) — declares the direction (span name),
  │     messaging.system/operation labels, the topic as Detail (never a label)
  │     and the operation's Service (the identity a governance rule matches)
  └─ chain.Run(ctx, g.exec, op, send)                     [publisher.go]
       — observe outermost, resilience (rate limit / breaker) inside, fault
         innermost; picker nil, RocketMQ owns addressing. The observer emits
         span + messaging.client.* metrics + access log from the declaration;
         a rejection returns a resilience sentinel and the send never reaches
         the wire.
```

The consumer direction runs each delivered message through the INBOUND handle
instead: observe → admission (rate limit / bulkhead / fault) → handler
[messaging.go].

Wrap order inside `center.ExecutorFor("rocketmq", service)` [cloud/governance/runtime.go], called
by the direction bean when it attaches its head: `mgr.ExecutorFor("rocketmq", service)` — mgr being the injected
`*resilience.Manager` — returns the fully assembled executor (core breaker/limiter/retry wrapped by
the resilience observer — outcome counters + access log) → wrapped outermost by
`inj.WrapClientExecutor(...)` (runtime fault injection from the injected `*clientfault.Manager`;
the injected error flows through the inner retry loop, so the breaker counts it). The `*resilience.Manager`
is required — the container always supplies it; there is no unmanaged/observe-only fallback.

- The driver's `Publish` runs the outbound chain and its consume path the inbound handle; both
  are governed. **NOT governed or instrumented**: anything driven directly on the raw SDK
  client (`SendSync`, `SendAsync`, a raw push consumer). There is no manual span helper — the
  raw client is the escape hatch.
- Service label is `rocketmq:<name-servers>` — the comma-joined `name-servers` list, same
  convention as the kafka starters. Two config entries pointing at the same name-server cluster
  therefore share one governance service (the `name-servers` segment never reaches the label;
  see §6).
- With governance off, `mgr.ExecutorFor` yields a transparent pass-through, so a driver publish
  behaves exactly like a raw `SendSync` (proved by TestGovernedProducerRunsThroughExecutor).
- Rejections (rate limit / open breaker) return a resilience sentinel error and **never invoke the
  send** (proved by TestGovernedProducerRejectionSkipsSend).

### 2.3 One publish, layer by layer (driver path)

`pub.Publish(ctx, &messaging.Message{Key, Payload, Headers})` [messaging.go]:

1. A `primitive.Message` is built for the publisher's fixed topic; `Key` (single string) becomes
   the message keys via `WithKeys`; each Header entry becomes a user property.
2. If the ctx carries the load-test marker, `x-traffic=loadtest` is added to the user properties
   [traffic.go:60].
3. The governed producer declares the publish (`operation("send", msg.Topic)`) and runs it
   through `chain.Run`: the direction names the span, `messaging.system`/`messaging.operation`
   are the bounded labels, and the topic is per-call Detail — it reaches the span and the log,
   never a metric label.
4. `producer.SendSync(attemptCtx, msg)` — synchronous, blocks until broker ack; the W3C trace
   context is injected into the message user properties from the attempt ctx, so the traceparent
   carries the executor's span.
5. The resilience observer (the single emitter) records the outcome on
   `messaging.client.operation.duration` (call level), `messaging.client.attempt.duration`
   (per retry) and `messaging.client.active_requests`, and writes one access log
   (`_app_rocketmq_access`).

### 2.4 One consume, layer by layer (driver path)

The SDK push-consumer goroutines invoke the starter's handler [messaging.go]:

1. `messaging.Recover` was pre-wrapped at Subscribe so a handler panic becomes a normal
   error (nack/redelivery) instead of unwinding the SDK goroutine.
2. Per message: the driver extracts the upstream W3C trace from the user properties
   (`extractTraceContext`), declares the consume (`operation("consume", topic)`) onto the handler
   ctx, and runs it through the consumer's inbound handle (`Consumer.inb`) — observe → admission →
   handler — so the consumer span, metrics and access log come from the declaration and a
   governance refusal never reaches the handler.
3. The `x-traffic` property is mapped back onto the ctx, so the handler sees
   `traffic.IsLoadTest(ctx, prop)`.
4. `fromMessageExt` builds the envelope: `Key` from the KEYS property, `Payload` = body,
   `Headers` = **all** user properties, `Timestamp` from StoreTimestamp [messaging.go].
5. Handler error → logged at Error + `ConsumeRetryLater` (broker redelivers per RocketMQ retry
   semantics); a governance **refusal** → logged at Warn + `ConsumeRetryLater` WITHOUT an error,
   so a busy instance is never reported as a poisoned message; success → `ConsumeSuccess`
   [messaging.go].

Known mapping drops (both directions) — all verified in messaging.go:

| Field | Publish (envelope → RocketMQ) | Consume (RocketMQ → envelope) |
|---|---|---|
| Key | single string → single message key | KEYS property read back as one string; multi-key producers get a joined value, not the original list |
| Headers | entries → user properties, verbatim | ALL properties returned, including SDK-internal ones (`traceparent`, KEYS, `x-traffic`) — they leak into `msg.Headers` |
| Tags | **no mapping** — `messaging.Message` has no tag concept; driver publishes untagged messages | **no mapping** — subscription hardcodes selector `TAG *`; tag-filtered consumption needs the raw client |
| Timestamp | not sent | StoreTimestamp (broker store time), not BornTimestamp |
| Topic | fixed at NewPublisher | not surfaced on the envelope |

The round trip that does survive cleanly: Payload, custom Headers, Key (single), and the trace
context — exactly what [example/main.go] asserts and what TestFromMessageExt covers
[rocketmq_test.go:102-117].

---

## 3. Per-key behavior reference

All keys live under `spring.messaging.<name>.` (per-instance prefix binding via
`conf.BindByBackend`, not the absolute-property Pool rule). Eight value tags in the starter
(including `driver`) — reconciled with the grep, no extras on either side.

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `backend` | string | — | **Required**; must be `rocketmq`. Selects the implementation. | — |
| `name-servers` | []string | — | **Required** (`expr:"len($) > 0"` [config.go:35]). Address list of the RocketMQ NameServer. Also feeds the ping probe. | Missing/empty → bind-time validation error. |
| `instance-name` | string | `""` | Distinguishes clients on one host. Empty is safe: the SDK rewrites "DEFAULT" to a per-producer/consumer unique name (see the README's design notes). Set it to make remoting clients share one connection pool. | Unnecessary explicit value → shared pool where you wanted isolation. |
| `access-key` | string | `""` | ACL access key. ⚠ Must pair with `secret-key` — one-sided fails the boot with an error naming the client [starter.go:60-62]. | One-sided → boot error; wrong value → first produce/consume fails (probe is TCP-only). |
| `secret-key` | string | `""` | ACL secret key pairing with access-key [config.go:48]. | Same as above. |
| `ping` | bool | `false` | Opt-in TCP dial against the name server list at bean creation; first reachable address satisfies it, 3s per dial [driver.go:146-160]. | true → wrong addresses abort boot; false → surface only on first use. |
| `ping-timeout` | duration | `1500ms` | Budget of the `ping` startup probe: one dial, TLS handshake, auth and a trivial request. Raise it only for a genuinely slow handshake; a server that is not up yet is a reason to leave `ping` off. | Too small → boot fails on a slow handshake; huge → slow boot when the server is down. |
| `timeout` | duration | `""` | Static call timeout for **publishes**, used only when no pushed governance rule names one. | — |
| `connect-timeout` | duration | `""` | Static per-attempt connection-establishment budget for publishes. | — |
| `retry.*` | block | none | Static retry schedule for publishes (`max-retries`, `initial-interval`, `multiplier`, `max-interval`, `randomization-factor`, `retry-budget`). Absent = exactly once: publishing is not idempotent, so a retry here is a second message. | Declaring it duplicates messages. |

Governance is applied on both edges: a **publish** runs the outbound chain (observe → rate limit/breaker → fault), and each **delivered message** runs the inbound path (observe → admission: rate limit/bulkhead/fault → handler). A refused delivery asks RocketMQ for a later redelivery (`ConsumeRetryLater`) and is not reported as a poisoned message.

---

## 4. Verification & fault drills

### 4.1 Round trip incl. driver mapping field survival

Run [example/check.sh](example/check.sh) (compose with `-p` isolation, topic creation, marker
gating — see it for why each gate exists), or manually:

```bash
go run .                                  # expect "Response from server: value"
```

The example asserts Payload and custom Headers survive the round trip [example/main.go:110-120].
To assert Key survival yourself, log `msg.Key` in the handler — expect the same single string.

### 4.2 Broker-down ping probe

```properties
spring.messaging.a.backend=rocketmq

spring.messaging.a.name-servers=127.0.0.1:19876   # nothing listening
spring.messaging.a.ping=true                      # opt in to the boot probe
```

Boot fails with "rocketmq name server probe failed on ..." [starter.go:74-79] when `ping=true`;
the default (`ping=false`) lets the same config boot fine and fail on first use. Note the probe
proves reachability only — a valid TCP endpoint with wrong ACL still boots.

### 4.3 Guarded vs unguarded

With a governance rate-limit policy on service `rocketmq:127.0.0.1:9876` (label = `rocketmq:` +
comma-joined name-servers — check it matches your governance rules):

- Hammer the driver's `Publish` (the only governed publish path) → rejections return
  `resilience.ErrRateLimited`, the send is never invoked, and
  `resilience.client.calls` records appear with `resilience.error_type=rate_limited`, alongside one access log
  per call (`_app_rocketmq_access`, or `_app_resilience` on the fallback path)
  [cloud/governance/dataplane/outbound/resilience/observe.go].
- Raw `SendSync` called directly on a producer is unguarded (§2.2): it is the app's own path and
  has no executor around it. That contrast IS the §2.2 boundary.

### 4.4 Governance label check

```bash
curl -s :9464/metrics | grep resilience_calls
# attribute resilience.service / service label must be "rocketmq:127.0.0.1:9876" —
# the name-server list, NOT the config entry name (§2.2)
```

### 4.5 Metrics / span / log reads

- Driver path (declared operations, emitted by the resilience layer): spans named `publish` /
  `consume`, histogram `messaging.client.operation.duration` (call level, unit s),
  `messaging.client.attempt.duration` (attempt level, one record per retry) and up-down counter
  `messaging.client.active_requests`; attributes `messaging.system=rocketmq`,
  `messaging.operation=publish|consume`, plus `status` and the topic as span/log detail. The
  `resilience.client.calls` counter always counts the call. Access log tag `_app_rocketmq_access`:
  fields `messaging.operation`, `messaging.destination.name` (truncated to 512), `status`,
  `duration_ms`; success with a topic at Debug, error at Warn.
- Guarded path (undeclared fallback): histogram `resilience.client.duration` and counter
  `resilience.client.calls` (with the total `resilience.error_type`), log tag `_app_resilience`.
- Manual helpers (raw client): spans `rocketmq.produce` / `rocketmq.consume <topic>` from tracer
  `go-spring.org/starter-rocketmq` with `messaging.system/destination.name/operation` attributes
  [publisher.go]; W3C context rides the user properties via `msgCarrier` (round-trip proved by
  TestMsgCarrierRoundTrip [rocketmq_test.go:74-98]). [example-otel](example-otel/main.go) verifies
  the linked spans land in Jaeger (`:16686`, service `rocketmq-otel-example`).
- Load-test marker drill: publish under a ctx marked by the traffic layer; inside the consumer
  handler `traffic.IsLoadTest(ctx, prop)` is true via the `x-traffic` property [messaging.go].

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Boot fails "name server probe failed" | Wrong/unreachable `name-servers` | Fix the list; the probe dials each address with a 3s budget [driver.go:149]. |
| Boot fails "access-key and secret-key must be set together" | One-sided ACL key [starter.go:60] | Set both or neither. |
| Subscribe fails right after topic creation | Route not yet visible on the name server (heartbeat lag, up to 60s) | Gate on `mqadmin topicList -n namesrv:9876` before starting the app (see check.sh); example-otel creates the topic with the SDK admin API first. |
| Consumer silently receives nothing | Topic missing at Subscribe time, or wrong consumer group | Create the topic up front; remember the group is the competing-consumers unit. |
| No resilience effect on a raw `SendSync` | The raw send path is not guarded; only the messaging Driver is | Use the Driver for governed sends (§2.2). |
| Everything works, no traces | starter-otel not imported | All OTel helpers are silent no-ops without it [publisher.go:46-48]. |
| SDK connection/rebalance logs missing | The starter does not bridge rlog; SDK logs stay on its own logger | Look at stderr and set `ROCKETMQ_GO_LOG_LEVEL` before start (default `Info`). |
| Consumer keeps redelivering | Handler returns error → ConsumeRetryLater forever | Fix the handler; there is no DLQ wiring in the driver — use RocketMQ's retry/DLQ semantics with the raw client if needed. |
| Duplicate processing after redeploy | Same group + rebalancing; StoreTimestamp-based envelope | Expected RocketMQ clustering behavior; see official docs on consumer groups. |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 7 (all in Config) |
| Required | 1 (`name-servers`) |
| Quickstart external deps | 2 (namesrv + broker, one compose) |
| "Watch out" entries | 6 |

Design suspects (audit ledger; from the previous doc unless noted):

- No TLS config surface though the SDK supports it (carried over, unfixed).
- Driver Subscribe hardcodes a `TAG *` selector; no tag sub-expression support, and
  `messaging.Message` cannot carry tags at all (§2.4 table) (carried over, unfixed).
- Driver Timestamp uses StoreTimestamp, not born time (carried over, unfixed).
- Consume envelope leaks SDK-internal user properties (`traceparent`, KEYS, `x-traffic`) into
  `Headers`, and multi-key round trips return a joined string (§2.4; new).
- The `name-servers` segment of the service label is dead — `ResourceLabel` returns at the
  client name, so the passed address list can never appear in the label (§2.2; new; the previous
  doc's `rocketmq|<name>|<name-servers>` label claim was wrong and is corrected here).
- The messaging Driver is the only governed/instrumented path: publish on the outbound chain,
  consume on the inbound handle; raw direct SDK calls stay unguarded and uninstrumented by
  design (§2.2, §2.3, §2.4).
