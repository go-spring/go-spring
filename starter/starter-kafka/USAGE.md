# starter-kafka Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `config.go`, `messaging.go`, `publisher.go`, `driver.go`)
and the runnable [example/](example/), [example-cloudnative/](example-cloudnative/),
[example-otel/](example-otel/) — file:line spot-checks in brackets below. **Kafka broker
semantics and the franz-go API belong to [franz-go's documentation](https://github.com/twmb/franz-go)
and [kafka.apache.org](https://kafka.apache.org/documentation/)** — below is go-spring's increment.

**Activation**: any `spring.messaging` property (the module is `gs.Module(gs.OnProperty("spring.messaging.publisher|consumer"))`,
a prefix check [starter.go:36,54]). Every `spring.messaging.publisher|consumer.<name>` entry whose `backend` is `kafka` is one
instance: a `messaging.Publisher` bean, or a consumer `gs.Server`. **No health indicator is registered
by the starter** — see §4.1 for the app-side pattern.

---

## 1. Complete worked project

A producer + consumer service using the messaging driver, with health probes, metrics, tracing and runtime governance. Files: `go.mod`, `main.go`, `service.go`, `conf/app.properties`.

**go.mod** (deps that matter): `github.com/twmb/franz-go/pkg/kgo`, `go-spring.org/spring`,
`go-spring.org/cloud`, `go-spring.org/starter-kafka`, plus optional `starter-actuator`
(probes + /metrics), `starter-otel` (trace/metric export).

**main.go**:

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-kafka"
    _ "go-spring.org/starter-otel"
    _ "demo/service"
)

func main() { gs.Run() }
```

**service.go** — publish and consume `messaging.Message` envelopes through the driver, plus the
health-indicator escape hatch:

```go
package service

import (
    "context"
    "time"

    "go-spring.org/cloud/actuator/health"
    "go-spring.org/cloud/messaging"
    "go-spring.org/spring/gs"
    "go-spring.org/starter-kafka"
)

type Service struct {
    Pub *StarterKafka.Publisher `autowire:"a"` // messaging entry, injectable by instance name
}

// Health* implements health.Indicator; the starter registers none itself, so
// the app exports the Ping probe (readiness+startup groups, critical).
func (s *Service) HealthName() string { return "kafka:a" }
func (s *Service) HealthGroups() []health.Group { return []health.Group{health.GroupReadiness, health.GroupStartup} }
func (s *Service) IsCritical() bool { return true }
func (s *Service) CheckHealth(ctx context.Context) error {
    pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
    defer cancel()
    return s.Pub.Ping(pingCtx)
}

func init() {
    gs.Provide(func(s *Service) (messaging.Driver, error) {
        // nil propagator → traffic.NewDefaultPropagator(traffic.DefaultBinding())
        return StarterKafka.NewDriver(s.Client, nil), nil
    })
    gs.Provide(func(b messaging.Driver) gs.Runner {
        return func(ctx context.Context) {
            pub, _ := b.NewPublisher(ctx, "hello")
            _ = pub.Publish(ctx, &messaging.Message{
                Key: "k1", Payload: []byte("value"),
                Headers: map[string]string{"origin": "demo"},
            })
            // group comes from client config — the group arg here is dead (§2.3)!
            sub, _ := b.NewSubscriber(ctx, "hello", "")
            _ = sub.Subscribe(ctx, func(ctx context.Context, m *messaging.Message) error {
                return nil // errors are only logged — see §2.3
            })
        }
    })
}
```

**conf/app.properties** — the complete, commented surface actually used above:

```properties
spring.messaging.a.backend=kafka

# --- kafka instance "a" (producer + consumer in one client) ------------------
spring.messaging.a.brokers=127.0.0.1:9092
spring.messaging.a.topic=hello
spring.messaging.a.group=hello-group

# SASL / TLS are off against a plaintext dev broker; on a secured cluster set
# sasl.enabled/mechanism/username/password + tls.enabled/ca-file (see §3).

# --- actuator + otel --------------------------------------------------------
spring.http.server.enabled=false
spring.actuator.addr=:9370
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.metrics.exporter=prometheus

# --- governance (rate limit on the sync produce path) -----------------------
# NOTE: governance RULES go in conf/governance.properties, wired by the example's source starter (source.go) (see cloud/governance/controlplane/source's USAGE).
spring.resilience.driver=default
spring.governance.client.resilience.rate-limit=8
```

**Verify** (broker startup mirrors [example/docker-compose.yml](example/docker-compose.yml) —
KRaft mode, auto-create topics, port 127.0.0.1:9092):

```bash
docker compose up -d                        # bitnami/kafka:3.7, KRaft single node
# wait for the port, broker boot is slow (~30s)
go run .                                    # boot fails fast if brokers unreachable
curl -s :9370/readyz | jq .                 # kafka:a component (app-side indicator)
grep kafka.access app.log | tail -3         # publish/consume access records
```

The self-asserting smoke test is [example/check.sh](example/check.sh); the governance/health/
dync combo is [example-cloudnative/](example-cloudnative/) (`go run .` prints health /
round-trip / resilience / hot-reload lines and exits 0).

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-kafka
  └─ gs.Module(OnProperty("spring.messaging")) fires when any spring.messaging.* key exists
        └─ conf.BindByBackend("${spring.messaging}", "kafka") → one Config per <name> entry
              └─ Provide(newClient, IndexArg(name,c), IndexArg(3,?Driver)).Name(<name>) [starter.go:39-45]
              .Destroy(destroyClient)

gs.Run()
  ├─ ctor newClient [starter.go:96]:
  │   1. optional Driver bean — none → bundled DefaultDriver                [starter.go:101-102]
  │   2. d.CreateClient(ctx, c, center): full client assembly — the driver
  │      builds the raw client and returns it. center is the injected
  │      *governance.Runtime (the family's sole injection point: it hands out the
  │      resilience/fault/loadbalance authorities — e.g. center.ExecutorFor("kafka",
  │      "kafka:<brokers>")). Governance is applied one step up, by the
  │      direction bean that owns the returned client  [driver.go:78,122; starter.go:109,120]
  │   3. then probe (when ping=true): Ping with 10s timeout — bad
  │      brokers/credentials/TLS fail the boot instead of the first produce; a failed ping
  │      abandons the client, chain and all                  [starter.go:113,119]
  ├─ no Init hook; the client is ready after the ctor; nothing
  │  patches it — governance was applied inside the constructor
  ├─ Destroy(destroyClient) [starter.go:130]:
  │   closeResilience (executor Close) → Flush(10s ctx) → Close.
  │   ⚠ a Flush failure is logged as ERROR (messages may be LOST) and returned — buffered
  │   records that never reached the broker are lost on shutdown.
```

**Assembly extension point**: client assembly is owned by a `Driver` (interface, `driver.go:37-63`).
A company/umbrella starter may provide its own `Driver` as an **optional container bean** (a
`gs.Provide(func() StarterKafka.Driver{...})`, so it can inject config bound from the properties
file at wiring time); every instance under `spring.messaging` is then built through it. When no such
bean exists the starter registers the bundled `DefaultDriver` as the default Driver bean (`OnMissingBean`); every instance is built through
assembly (`starter.go:100-102`). When several Driver beans coexist, an entry selects one
by name: `spring.messaging.<name>.driver = <bean-name>` (unset = inject the single Driver
bean by type; naming a missing bean fails startup). There is no family-wide fallback bucket;
each entry is its own instance.

`CreateClient` receives the injected `*governance.Runtime` — the family's sole injection point — and
returns the raw client; governance is applied one step up, by the direction bean that owns that
raw `*kgo.Client` and builds its chain at construction, so nothing patches the client afterwards. The messaging Driver is
the only entry; the raw client is package-private, so nothing can bypass the chain.

### 2.2 Client assembly — what DefaultDriver installs, in order

`DefaultDriver.CreateClient` builds one `kgo.NewClient` call and returns the raw client
[driver.go:78-124]:

1. `kgo.SeedBrokers(strings.Split(c.Brokers, ",")...)` — brokers is a CSV of seeds; the client
   learns the full cluster itself.
2. `kgo.WithHooks(kt.Hooks()...)` [driver.go:75] — **kotel (tracer+meter) hooks**. kotel owns
   the broker/client-level spans and metrics (`messaging.kafka.*`); the per-message signals are
   declared by this starter and emitted by the resilience executor (§2.3, §4.5), so no second
   hook is installed and no signal is duplicated.
 4. `kgo.ConsumerGroup` / `kgo.ConsumeTopics` from `group`/`topic` config — **fixed at
   construction**; that is a franz-go constraint the driver inherits (§2.3).
5. SASL mechanism, TLS (`c.TLS.BuildClient()`), and a fixed producer policy (`RequiredAcks=AllISRAcks`, keeping idempotent writes; franz-go batch/compression defaults).
6. returns the raw client — no governance step here: the bundled default ignores `center`, and
   governance is applied one step up by the direction bean that owns the returned client (see
   §2.1 step 2 and §4.5).

Only the startup ping is deliberately **not** in the driver — it is the starter's lifecycle
concern [starter.go:113]. Resilience wiring **is** in the driver now: it is applied while the
client is built, not by a later step.

### 2.3 One publish and one consume through the driver, layer by layer

`Publish(ctx, msg)` on a publisher bound to topic `hello` [messaging.go:78-94]:

1. Envelope → `kgo.Record`: `Topic` = the publisher's bound topic, `Value` = Payload,
   `Headers` = the envelope headers (nil when empty), `Key` only when non-empty [messaging.go:79-86].
   ⚠ `msg.Timestamp` is **not** mapped — the broker stamps the record.
2. OTel propagator injects W3C trace context into record headers via `recordCarrier`
   [messaging.go:87] (no-op without starter-otel); `prop.Inject` then stamps the load-test
   marker into a record header (a no-op outside load-test traffic), so the consumer
   recognises synthetic load.
4. The driver's publish runs through the client's outbound chain (`chain.Run`): the executor
   declares/emits the span, the call-level/attempt-level duration histograms, the calls counter
   and the one access log. kotel's own produce span + client metrics still fire inside the
   client (third-party instrumentation this starter enables).

`Subscribe(ctx, handler)` on a subscriber bound to topic `hello` [messaging.go:109-144]:

1. `messaging.Recover` converts handler panics into the error path [messaging.go:112].
2. One background goroutine polls `cl.PollFetches` on a context derived from the Subscribe ctx
   via `context.WithoutCancel` + a cancel func held for Close [messaging.go:113].
3. Poll errors are logged (tag `log.TagAppDef`), `context.Canceled` suppressed [messaging.go:121-127].
4. Per record, filtered by `rec.Topic != s.topic` when a topic was given — a topic matching
   none of the configured topics silently filters everything [messaging.go:129-131].
5. Trace context extracted from record headers; load-test marker restored onto the message ctx;
   the consume's identity is declared (`operation(opConsume, rec.Topic)`) [messaging.go:132-140].
6. Handler invoked **under the client's resilience executor** with `fromRecord(rec)`: Key/Payload/
   Headers/Timestamp all survive the mapping [messaging.go:172-186]. The executor emits the consume's
   span, metrics and access log. ⚠ a handler error is still only logged afterwards — no
   nack/redelivery in this driver (franz-go group consumption commits regardless; design suspect,
   §6) — and retry is governance-only, so the document must configure no schedule for the
   label: re-running the handler in-process would be a second side effect.
7. `Close` cancels the loop and waits for `done`, idempotent via `sync.Once` [messaging.go:146-156].

Two driver traps inherited from the franz-go construction constraint [messaging.go:43-51 comment]:
`NewSubscriber(ctx, topic, group)` **silently drops the `group` argument** (use the client's
`group` config, messaging.go:68), and one client is a single consumer — one client bean per logical consumer.

### 2.4 The governed path is the messaging Driver

The messaging Driver is the only governed and instrumented entry:

- **Publish** runs the client's outbound chain (observe → rate limit/breaker → fault). On a
  rejection the produce is never invoked and the caller gets the sentinel error
  (`example-cloudnative` asserts bursts get `resilience.ErrRateLimited`).
- **Consume** runs each record through the client's inbound handle (observe → admission →
  handler). The client is built with `AutoCommitMarks`, so only records the subscriber marks are
  committed: a refused record is retried in place and never committed.
- The raw `*kgo.Client` is package-private: the producer/consumer beans are the only entries, so
  ungoverned produce/poll paths do not exist.

---

## 3. Per-key behavior reference

All keys live under `spring.messaging.<name>.*` — ctor-arg binding via `conf.BindByBackend` (real
per-instance prefix binding). `value:` tags reconciled against source: 22 keys total
(including `driver`).

### 3.1 Core

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `backend` | string | — | **Required**; must be `kafka`. Selects the implementation. | — |
| `brokers` | string | — | **Required** (`expr:"$ != ''"` [config.go:30]); CSV of seed brokers; also becomes the resilience service label `kafka:<brokers>`. | Empty → boot error; with `ping=true` a wrong-but-reachable host fails the 10s startup Ping. |
| `topic` | string | "" | Passed as `kgo.ConsumeTopics` — consumer topics fixed at construction; the driver subscriber filters by it. Empty = produce-only client. | Produce works, consume never delivers (no topic subscribed). |
| `group` | string | "" | Passed as `kgo.ConsumerGroup`; group semantics are Kafka's own (offsets, rebalancing — see kafka.apache.org). ⚠ the driver's `NewSubscriber` group arg is dead — this key is the only group switch. | Empty + topic set = ungrouped (random-group / eager) consumption; offsets not committed. |
| `ping` | bool | false | Opt-in startup connectivity probe: `cl.Ping` under `ping-timeout` [driver.go]. | true → unreachable brokers abort boot; false → surface on first produce/consume. |
| `ping-timeout` | duration | `1500ms` | Budget of the `ping` startup probe: one dial, TLS handshake, auth and a trivial request. Raise it only for a genuinely slow handshake; a server that is not up yet is a reason to leave `ping` off. | Too small → boot fails on a slow handshake; huge → slow boot when the server is down. |
| `timeout` | duration | `""` | Static call timeout for **synchronous produces**, used only when no pushed rule names one. | — |
| `connect-timeout` | duration | `""` | Static per-attempt connection-establishment budget for produces. | — |
| `retry.*` | block | none | Static retry schedule for produces. Absent = exactly once: a produce is not idempotent. | Declaring it duplicates messages. |

Publish runs the outbound chain (observe → rate limit/breaker → fault); each **consumed record** runs the inbound path (observe → admission → handler). The client is built with `AutoCommitMarks`, so only offsets the subscriber MARKS are committed: a record refused by governance is retried in place and never committed, hence redelivered rather than lost.

The `driver` key names the Driver bean for this entry: unset → assembly is owned by the
optional Driver bean injected by type (see §2.1) or the bundled `DefaultDriver`; set → that
bean by name, and naming a missing bean fails startup. (`driver` in a conf below refers to the
governance-resilience `spring.resilience.driver` selecting the resilience backend, not this starter.)

### 3.2 SASL

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `sasl.enabled` | bool | false | Gates mechanism assembly [driver.go:94-100]. | Enabled without credentials → Ping auth failure at boot (when `ping=true`). |
| `sasl.mechanism` | string | `plain` | `plain` / `scram-sha-256` / `scram-sha-512`, case-insensitive [driver.go:127-138]. | Any other value → CreateClient error at boot. |
| `sasl.username` / `sasl.password` | string | "" | Passed to the mechanism. | Wrong → 10s Ping failure at boot (when `ping=true`). |

### 3.3 TLS

Shared `security` block — property names uniform across starters [config.go:43-47].

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `tls.enabled` | bool | false | `c.TLS.BuildClient()` → `kgo.DialTLSConfig` [driver.go:100-108]. | — |
| `tls.cert-file` / `tls.key-file` | string | "" | mTLS client cert pair. | Half a pair → `tls.Build` boot error. |
| `tls.ca-file` | string | "" | CA to verify the broker. | Missing against a private CA → Ping TLS failure (when `ping=true`). |
| `tls.server-name` | string | "" | SNI/verification name. | Mismatch → verification failure. |
| `tls.insecure-skip-verify` | bool | false | Skips verification. | true in prod = silent MITM exposure. |

### 3.4 Producer

Zero values keep franz-go defaults [config.go:79-80].

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|

---

## 4. Verification & fault drills

### 4.1 Health (app-side indicator)

The starter registers no indicator; the app exports one (as in §1 / example-cloudnative
[main.go:76-97]):

```bash
curl -s :9370/readyz | jq .          # component "kafka:a", readiness+startup groups, critical
docker stop starter-kafka            # Ping probe fails
curl -s :9370/readyz                 # 503 OUT_OF_SERVICE
```

Placement in readiness/startup (never liveness — a broker outage must not restart the pod) is the app's call.

### 4.2 Round-trip + which fields survive the driver mapping

```bash
go run .    # §1 service: publish Key=k1 Payload=value Header origin=demo, consume prints it
grep kafka.access app.log | tail -2   # publish record (with duration) + consume record
```

Surviving fields: Key, Payload, Headers, and the broker-stamped Timestamp on consume
[messaging.go:172-186]. Dropped: `msg.Timestamp` on publish; a `Headers` entry colliding with the
W3C trace keys or the load-test header is overwritten by the inject step [messaging.go:87-92].

### 4.3 Guarded vs unguarded produce

```bash
# example-cloudnative with spring.governance.client.resilience.rate-limit=8:
go run .    # prints "resilience: N produce admitted, M rejected with ErrRateLimited"
```

The same burst via the **driver** publisher is limited identically — it rides the same executor
(§2.3 step 4); only a direct raw `ProduceSync` on the client bean bypasses it. Flip `spring.governance.*` in the watched source to change policy without
restart (governance center hot-reload).

### 4.4 Governance label check

The service label is `kafka:<brokers>` — exactly the `brokers` string, not a per-topic or
per-client-name label [starter.go:83]. Two client beans sharing one broker list share one
limiter/breaker; verify via the resilience outcome counters
(`curl -s :9370/metrics | grep resilience`) while hammering the Driver publisher.

### 4.5 Traces / metrics / log tags

- This starter **declares** each operation's identity (span name `publish`/`consume`, metric
  prefix `messaging.client`, labels `messaging.system` + `messaging.operation`, topic as Detail);
  the **resilience layer emits** the signals from the one point that sees a whole call — the span,
  the call-level `messaging.client.operation.duration`, the attempt-level
  `messaging.client.attempt.duration`, the in-flight `messaging.client.active_requests` gauge and
  the access log [publisher.go]. Both directions are covered: the produce path
  (the Driver publisher) and the consume path (each delivered record).
- kotel additionally emits broker/client-level spans + `messaging.kafka.*` metrics inside the
  client — third-party instrumentation this starter merely enables, unchanged here (see
  [kotel](https://github.com/twmb/franz-go/tree/main/plugin/kotel)). example-otel ships OTLP
  gRPC → Jaeger on :4317; check the UI for linked produce/consume spans (trace context rides
  record headers, §2.3 steps 2/5).
- Access log tag `kafka.access` (rendered `_app_kafka_access`): op names `publish` and
  `consume`, both carrying duration and the topic; the level follows the outcome (failure Warn,
  success-with-topic Debug, success-without-topic Info).
- franz-go keeps its default (no-op) logger: broker connects, request failures and reconnects
  are not logged by the starter. A custom driver can add `kgo.WithLogger(...)` if needed.

### 4.6 Broker-down ping probe

```bash
docker compose down && go run .   # with ping=true: boot fails within ~10s: "failed to ping kafka: <brokers>"
```

Mid-run broker loss: poll errors in the log (tag `log.TagAppDef`) and per-call produce errors;
franz-go reconnects automatically (its own semantics).

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Boot fails "failed to ping kafka" | Unreachable brokers / wrong SASL / TLS mismatch | Fix connectivity or credentials; the 10s probe runs only when `ping=true`. |
| Boot fails "unsupported kafka sasl mechanism / required-acks / compression" | Typo in an enum key | Exact-match enums (case-insensitive); correct the value. |
| Driver consumer never receives | `NewSubscriber` topic ≠ configured `topic`, or `topic` empty | Topic must equal the client's `topic`; silent filter otherwise. |
| Driver consumer group "ignored" | `NewSubscriber` group arg is dead | Set `spring.messaging.<name>.group` (fixed at construction). |
| No rate limit despite spring.governance.* on | Calling raw `ProduceSync` on the client bean | Only the messaging Driver's publish/subscribe are governed. |
| No traces/metrics | starter-otel not imported | kotel and the resilience emitter ride the OTel globals; import starter-otel. |
| No `messaging.client.*` metrics/logs | the call bypassed the declaration | Only the messaging Driver's publish/consume declare; raw `ProduceSync`/`PollFetches` on the client bean emit nothing. |
| No access log lines | log tag filtered | Check the `kafka.access` tag filter. |
| Handler errors vanish after a log line | By design: no nack/redelivery in this driver | Build retry/redelivery in the handler or use retry.go from messaging. |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 17 (3 core + 4 sasl + 6 tls + 4 producer) |
| Required | 1 (`brokers`) |
| Quickstart external deps | 1 (Kafka broker) |
| "Watch out" entries | 6 |

Design suspects (audit ledger; carried over from the previous edition, none fixed since):

- driver drops `NewSubscriber`'s `group` arg and silently filters on `topic` mismatch [messaging.go:68,129-131] — violates fail-fast.
- consume handler errors only logged, no nack/redelivery [messaging.go:137-139] — contradicts the Recover comment's framing [messaging.go:110-112].
- ~~`destroyClient` discards the Flush error~~ fixed: Flush failure now logs an ERROR naming
  the data-loss consequence and propagates out of the destroy hook.
- no health indicator from the starter (family asymmetry: redigo registers one).
- ~~resilience executors keyed by `*kgo.Client` pointer in package-level sync.Maps~~ fixed: the guard rides the client's own chain — the direction bean builds its chain over the raw client the Driver returns, so a custom Driver only has to return it [publisher.go:70-83].
