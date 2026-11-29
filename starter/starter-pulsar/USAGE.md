# starter-pulsar Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`config.go`, `starter.go`, `publisher.go`, `consumer.go`, `driver.go`,
`messaging.go`) and the runnable [example/](example/) / [example-otel/](example-otel/) — file:line
spot-checks in brackets below. **Pulsar semantics (subscriptions, keyed messages, properties,
retention/redelivery) are [Pulsar's own documentation](https://pulsar.apache.org/docs/next/client-libraries-go/)**
— everything below is go-spring's increment.

**Activation**: any `spring.messaging` property — the modules register under
`gs.OnProperty("spring.messaging.publisher|consumer")`, prefix checks [starter.go:32,50]. Every
`spring.messaging.publisher|consumer.<name>` entry whose `backend` is `pulsar` is one instance:
a `messaging.Publisher` bean, or a consumer `gs.Server`. The raw `pulsar.Client` is held privately
by each bean.

---

## 1. Complete worked project

A producer AND consumer service via the messaging.Driver, with native metrics, OTel tracing and
governance. File tree:

```
demo/
├── go.mod
├── main.go
├── messaging.go
└── conf/
    └── app.properties
```

**go.mod** (deps that matter):

```
require (
    github.com/apache/pulsar-client-go latest
    go-spring.org/spring               v1.3.x
    go-spring.org/starter-pulsar       latest
    go-spring.org/starter-actuator     latest   // optional: readiness + OTel metrics mount
    go-spring.org/starter-otel         latest   // optional: real trace export
)
```

**main.go**:

```go
package main

import (
    "go-spring.org/spring/gs"
    _ "demo/messaging"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-otel"
    _ "go-spring.org/starter-pulsar"
)

func main() { gs.Run() }
```

**messaging.go** — driver-based publish + consume:

```go
package messaging

import (
    "context"

    "github.com/apache/pulsar-client-go/pulsar"
    "go-spring.org/cloud/messaging"
    "go-spring.org/spring/gs"
    StarterPulsar "go-spring.org/starter-pulsar"
)

func init() {
    // Adapt the injected raw client to the broker-neutral Driver. gs.TagArg("main")
    // picks the spring.messaging.main instance; the driver bean is unnamed here.
    gs.Provide(StarterPulsar.NewDriver, gs.TagArg("main"))

    gs.Provide(func(b messaging.Driver) (gs.Rooter, error) {
        // Publisher: one producer for the topic, created lazily by the driver.
        pub, err := b.NewPublisher(context.Background(), "persistent://public/demo/orders")
        if err != nil {
            return nil, err
        }
        // Subscriber: "orders-group" becomes the Pulsar Shared subscription name.
        sub, err := b.NewSubscriber(context.Background(),
            "persistent://public/demo/orders", "orders-group")
        if err != nil {
            return nil, err
        }
        // Handler error → Nack → Pulsar redelivers [driver.go:147-151].
        err = sub.Subscribe(context.Background(), func(ctx context.Context, m *messaging.Message) error {
            return process(ctx, m) // Key/Payload/Headers/Timestamp all survived the round trip
        })
        if err != nil {
            return nil, err
        }

        return func(ctx context.Context) error {
            // Driver publish: the driver declares the publish (topic/direction)
            // and runs it under the resilience executor, which emits the span,
            // the messaging.client.* metrics and the access log, and injects the
            // W3C trace context into the message properties [driver.go].
            return pub.Publish(ctx, &messaging.Message{
                Key:     "user-42",                    // becomes the Pulsar message key
                Payload: []byte(`{"amt":100}`),
                Headers: map[string]string{"trace-ctx": "biz"}, // becomes Properties
            })
        }, nil
    })
}

**conf/app.properties** — the complete surface used above:

```properties
spring.messaging.main.backend=pulsar

# --- pulsar client (instance "main") ----------------------------------------
spring.messaging.main.url=pulsar://127.0.0.1:6650
spring.messaging.main.ping=true
# Lookup against a non-partitioned topic succeeds even if absent, so any
# ordinary topic is a safe probe target on a fresh standalone cluster.
spring.messaging.main.health-check-topic=persistent://public/demo/orders
spring.messaging.main.operation-timeout=30s
spring.messaging.main.connection-timeout=5s

# --- actuator + otel ---------------------------------------------------------
spring.actuator.addr=:9370
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=0        # OTel metrics via actuator only

# --- governance (breaker/limiter for service pulsar:pulsar://127.0.0.1:6650)
# (the file source is wired in source.go; no property key)
```

**Start Pulsar** (same as [example/docker-compose.yml](example/docker-compose.yml)):

```bash
docker run -d --name pulsar -p 127.0.0.1:6650:6650 -p 127.0.0.1:8080:8080 \
    apachepulsar/pulsar:3.2.0 bin/pulsar standalone
# readiness gate (port 6650 opens well before the broker is usable — example/check.sh:36-44):
for i in $(seq 1 60); do curl -fsS http://127.0.0.1:8080/admin/v2/brokers/health \
    | grep -qi ok && break; sleep 1; done
```

**Verify**:

```bash
go run .                                   # ping probe aborts boot if broker is dead
curl -s :9091/metrics | grep pulsar_client_ # native client metrics
curl -s :9370/metrics | grep messaging.client # declared-operation metrics (call + attempt)
grep -E '_app_pulsar|pulsar' app.log        # driver + client log lines (tag _app_def)
```

---

## 2. Assembly & timing

### 2.1 Bean lifecycle

```
import starter-pulsar
  └─ gs.Module(OnProperty("spring.messaging")) fires when any spring.messaging.* key exists
        └─ conf.BindByBackend("${spring.messaging}", "pulsar") → one Config per <name> entry   [starter.go:38-46]
              └─ Provide(newClient, IndexArg name+config, IndexArg 3,?Driver).Name(<name>)
                   .Destroy(destroyClient)

gs.Run()
  ├─ ctor newClient [starter.go:89]:
  │    1. optional Driver bean — none → DefaultDriver bean (OnMissingBean) [starter.go]
  │    2. d.CreateClient(ctx, name, c, center):
  │       ClientOptions, auth (mTLS>token-file>token), TLS,
  │       pulsar.NewClient, then the Ping probe: cl.TopicPartitions(HealthCheckTopic) —
  │       a lookup that exercises address+auth+TLS without producing; failure →
  │       cl.Close + boot error
  │    3. the direction bean keeps its own state: the publisher holds its
  │       executor + service label, the consumer its inbound handle
  ├─ readiness: no health indicator exists — the probe is boot-time only
  └─ SIGTERM → Publisher.Close releases its producers then cl.Close();
       Consumer.Stop cancels the receive loops, closes its consumers then
       cl.Close()
```

**Assembly extension point**: connection assembly is owned by a `Driver` (interface,
`driver.go`): `CreateClient(ctx, name string, c ConnConfig, center *governance.Runtime) (pulsar.Client, error)`.
The driver only dials and probes; the returned client is the raw `pulsar.Client`, and governance —
the outbound executor / inbound handle — is held by the direction beans themselves, resolved from
the runtime at construction. The default implementation's base is `DefaultDriver.Dial(ctx, name, c)`: a
company driver embeds `DefaultDriver` and calls `Dial` to reuse the options, probe and construction
logs, appending its own options where needed. A company/umbrella starter
may provide its own `Driver` as an **optional container bean** (a
`gs.Provide(func() StarterPulsar.Driver{...})`, so it can inject config bound from the properties
file at wiring time); every instance under `spring.messaging` is then built through it. When no such
bean exists the starter registers the bundled `DefaultDriver` as the default Driver bean
(`OnMissingBean`). When several Driver beans coexist, an entry selects one by
name: `spring.messaging.<name>.driver = <bean-name>` (unset = inject the single Driver bean by
type; naming a missing bean fails startup). There is no family-wide fallback bucket; each
entry is its own instance.

Note `newLogger()` bridges every pulsar-internal log line (connect/reconnect/lookup failures)
into go-spring's log under tag `_app_def` with a `pulsar: ` prefix [driver.go:208-223].

### 2.2 The guard/wrap mechanism — exact order and what is NOT guarded

The resilience executor attached in the ctor is driven through **one seam**, and
each call DECLARES its operation before entering it — the starter declares, the
resilience layer emits:

```
driver publish → PublishChain(EnsureID → LoadTest → govern → send)         [publisher.go]
  govern declares operation("send", topic) and runs
  chain.Run(ctx, exec, op, send)
  — observe outermost, resilience (rate limit/breaker) inside, fault innermost;
    picker nil (Pulsar owns addressing). The observer emits span + messaging.client.*
    metrics + access log from the declaration; a rejection returns a resilience
    sentinel and the send never reaches the wire.
```

The consumer direction runs each delivered message through the inbound handle
(observe → admission → fault → handler) [messaging.go].

**NOT guarded**: none. The raw `pulsar.Client` is package-private; the messaging
publisher and consumer are the only entries.

### 2.3 One driver publish, layer by layer

`pub.Publish(ctx, msg)` with `Key: "k"`, `Headers: h`, load-test marker on ctx
[messaging.go:104-131]:

1. Header copy: if `traffic.IsLoadTest(ctx, prop)`, headers are **copied** (caller's map never
   mutated) and `x-load-test=1` is added [messaging.go:110-118].
2. Envelope → `pulsar.ProducerMessage`: `Payload`, `Properties` (= headers), and **Key only
   when non-empty** [messaging.go:119-125]. Not mapped: `Timestamp` (messaging envelope has one;
   Pulsar sets publish time server-side) and any Pulsar-specific field (OrderingKey,
   DeliverAt…).
3. The driver's governed publisher declares the publish (`operation("send", topic)`):
   the direction names the span, `messaging.system`/`messaging.operation` are the
   bounded labels, and the topic is per-call Detail — it reaches the span and the log,
   never a metric label.
4. `producer.Send(attemptCtx, pm)` — synchronous, blocks until broker ack; the W3C trace
   context is injected into `pm.Properties` from the attempt ctx, so the traceparent
   carries the executor's span.
5. The resilience observer (the single emitter) records the outcome on
   `messaging.client.operation.duration` (call level), `messaging.client.attempt.duration`
   (per retry) and `messaging.client.active_requests`, and writes one access log. Publish and
   consume carry no call-site retry: retry is governance-only. Re-sending or re-running the
   handler is a second side effect, not a second attempt, so the document configures no
   schedule for the label; whoever writes that document owns its effects.

### 2.4 One driver consume, layer by layer

`sub.Subscribe(handler)` starts one background loop [messaging.go:156-196]:

1. Handler is wrapped in `messaging.Recover` — a panic becomes a normal error → Nack →
   redelivery, never an SDK-goroutine crash [messaging.go:159-161].
2. Loop ctx derives from `context.WithoutCancel(ctx)` — Close cancels it explicitly, the
   caller's ctx cancellation does not [messaging.go:157].
3. `c.Receive` → the loop extracts the upstream W3C trace from `msg.Properties()`
   (`extractTraceContext`), declares the consume (`operation("consume", topic)`) onto the
   handler ctx, and runs the handler under `guard` — so the resilience observer opens the
   consumer span, records the metrics and writes the access log from the declaration.
4. Load-test marker: if the producer stamped `x-load-test` in Properties, the handler ctx is
   re-marked via `prop.WithKind(ctx, traffic.KindLoadTest)` (the `prop.Extract` above).
5. `fromPulsarMsg` maps back: Pulsar `Key()` → envelope Key, `Payload()`, `Properties()` →
   Headers (including the injected `traceparent` — consumer headers gain keys), `PublishTime()`
   → Timestamp [driver.go]. Both directions preserve Key and Properties.
6. Handler error → `Nack` (redelivery per Shared-subscription semantics) + error log;
   success → `Ack(msg)`, a failed ack is logged as WARN (redelivery risk) [driver.go].
7. A `Receive` error that is not ctx-cancellation is logged and the loop retries [driver.go].

Close order: cancel loop ctx → wait for `done` (in-flight handler finishes) → `consumer.Close()`
[messaging.go:198-207]; publisher Close just calls `producer.Close()` and **discards its
error** [messaging.go:134-136].

---

## 3. Per-key behavior reference

All keys live under `spring.messaging.<name>.` (BindEach per-instance binding, NOT the
absolute-property Pool rule). 19 value tags found by grep (including `driver`) —
table covers every one.

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `backend` | string | — | **Required**; must be `pulsar`. Selects the implementation. | — |
| `url` | string | — | **Required** (`expr:"$ != ''"`). `pulsar://` plaintext or `pulsar+ssl://` TLS. Also becomes the resilience service label `pulsar\|<url>` [starter.go:76]. | Missing/empty → bind boot error. |
| `operation-timeout` | duration | 30s | Producer/subscribe/lookup timeout passed to ClientOptions [driver.go:72]. | Too low → intermittent CreateProducer failures. |
| `connection-timeout` | duration | 5s | TCP connect timeout [driver.go:73]. | — |
| `token` | string | — | JWT token value, OR a file path when `token-from-file=true` [driver.go:86-90]. ⚠ Auth priority: mTLS cert+key beats token if both set. | Wrong token → Ping probe fails at boot (when `ping=true`). |
| `token-from-file` | bool | false | Switches `token` to path interpretation. | true with a literal token → file-open failure. |
| `tls-trust-certs-file` | string | — | PEM CA bundle for broker verification [driver.go:74]. | Missing on `pulsar+ssl://` → handshake failure at probe. |
| `tls-cert-file` | string | — | Client cert; with `tls-key-file` also becomes the mTLS auth provider via `NewAuthenticationTLS` [driver.go:84-85]. ⚠ Only cert without key → silently no auth. | — |
| `tls-key-file` | string | — | Client private key pairing with cert [driver.go:76]. | — |
| `tls-allow-insecure` | bool | false | Disables server cert verification. Never in production. | true → MITM exposure. |
| `tls-validate-hostname` | bool | false | Hostname-in-cert verification; default preserves pulsar-client-go's default [config.go:63-66]. | — |
| `ping` | bool | false | Opt-in startup `TopicPartitions` probe [starter.go:107-114]. | true → dead broker aborts boot; false → surfaces only on first produce. |
| `timeout` | duration | `""` | Static call timeout for **synchronous produces**, used only when no pushed rule names one. | — |
| `connect-timeout` | duration | `""` | Static per-attempt connection-establishment budget for produces. | — |
| `retry.*` | block | none | Static retry schedule for produces. Absent = exactly once: a send is not idempotent. | Declaring it duplicates messages. |

Publish runs the outbound chain (observe → rate limit/breaker → fault); each **delivered message** runs the inbound path (observe → admission → handler). A refused delivery is Nacked, so Pulsar redelivers it after the consumer's negative-ack delay.
| `health-check-topic` | string | `persistent://public/default/__health_check` | Probe target; lookup on a non-partitioned topic succeeds even when absent [config.go:72-76]. | Partitioned/garbage topic name → probe error blocks boot. |
| `metrics` | group | — | Struct binding `value:"${metrics}"` [config.go:79]. | — |

The `driver` key names the Driver bean for this entry: unset → assembly is owned by the
optional Driver bean injected by type (see §2.1) or the bundled `DefaultDriver`; set → that
bean by name, and naming a missing bean fails startup.

trust the code.

---

## 4. Verification & fault drills

### 4.1 Boot-time ping probe

```bash
docker stop pulsar && go run .    # boot aborts: "pulsar broker probe failed on pulsar://..."
docker start pulsar && go run .   # boots once the admin health endpoint answers (§1 gate)
```

### 4.2 Message round-trip incl. driver mapping survival

Publish `Key="user-42"`, `Headers={"h1":"v1"}` per §1; in the handler log
`m.Key, m.Headers["h1"], string(m.Payload)` — all three survive, plus injected
`traceparent` in Headers. Verify with the example's smoke path (`example/check.sh`).

### 4.3 Guarded vs unguarded (governance label check)

```yaml
# conf/governance.yaml
spring:
  governance:
    driver: default
    resilience:
      breaker:
        enabled: true
        min-calls: 4
        failure-rate: 50
```

Service label is `pulsar:pulsar://127.0.0.1:6650` [starter.go:76]. Kill the broker, then
hammer the driver `Publish` → after the
threshold the breaker opens, calls fail fast with a resilience sentinel, and the
`messaging.client.*` (declared-operation) and `resilience.client.*` counters appear. The
unguarded contrast is `producer.SendAsync` and the lifecycle calls (`CreateProducer` /
`Subscribe`): they block into the client's own retry/timeout, no sentinel, no breaker — that
contrast IS the §2.2 boundary.

### 4.4 Metrics / span / log reads

- Native: `curl -s :9091/metrics | grep pulsar_client_` (producer/consumer/connection stats;
  separate per-instance registry so instances never collide [publisher.go:85-100]).
- OTel: the declared operations emit spans named `publish` / `consume` from the resilience
  layer (traces link via W3C context in Properties), plus `messaging.client.operation.duration`
  and `messaging.client.attempt.duration`; manual app spans are named `pulsar.produce` /
  `pulsar.consume <topic>` with `messaging.system=pulsar` [consumer.go]. Check Jaeger
  (`:16686`) after traffic.
- Logs: driver handler/receive errors and all bridged client-internal lines land under the
  `_app_def` tag with `pulsar: ` prefix.

### 4.5 Shutdown drill

SIGTERM → the publisher closes its producers and the client, the consumer cancels and drains
its receive loops before closing its consumers and the client. Subscriber Close drains its loop before consumer.Close
[messaging.go:198-207]. Watch the log for a clean exit; :9091 stops serving.

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Boot fails "pulsar broker probe failed" | Broker down / wrong url / auth / TLS | Fix connectivity; 6650 open ≠ ready, gate on `:8080/admin/v2/brokers/health`. |
| No traces | starter-otel not imported | Import it; all helpers are silent no-ops without it. |
| Messages redelivered though handler succeeded | Ack failed (WARN logged) [messaging.go] | Check broker ack permission; suspect listed in §6. |
| Consumer never gets messages | Wrong subscription name / Shared vs topic semantics | `group` maps 1:1 to subscription; empty group derives `go-spring-<topic>` [messaging.go:77-92]. |
| Expecting token auth, broker refuses | mTLS cert+key set → token ignored (priority order) [driver.go:83-90] | Remove cert/key or disable mTLS requirement. |
| Handler panic kills nothing but message reappears | Recover converts panic → Nack | Expected; fix the handler. |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 17 value tags |
| Required | 1 (`url`) |
| Quickstart external deps | 1 (Pulsar standalone) |
| "Watch out" entries | 8 |

Design suspects (audit ledger): the client is package-private so there is no ungoverned
path; the listen failure is swallowed; both driver Publish and the
driver's consume loop now declare their operation and run under the same executor as the raw
path, so the starter emits nothing per call — the resilience layer is the single emitter
(`SendAsync` and the lifecycle calls remain unguarded); a failed
consumer `Ack` is WARN-logged; `producer.Close()` has no
error return so publisher Close cannot fail; no runtime health indicator
(the ping probe is boot-only — a broker dying later is invisible to actuator); `schema.json`
