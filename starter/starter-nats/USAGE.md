# starter-nats Usage — Reference

Detailed usage reference. Overview: [README.md](README.md). All behavior claims are verified
against the starter source (`starter.go`, `config.go`, `client.go`, `publisher.go`,
`driver.go`, `messaging.go`) and the runnable [example/](example/) / [example-otel/](example-otel/).
**NATS semantics (core NATS, queue groups, subject wildcards, drain) are
[nats.go's own documentation](https://docs.nats.io/)** — everything below is go-spring's increment.

**Activation**: any `spring.messaging` property activates the module; `conf.BindByBackend` claims
only entries whose `backend` is `nats`, and each such publisher/consumer entry registers one
direction bean named `<name>`: a `*Publisher`, or the consumer `gs.Server`. No entries →
starter registers nothing. Multi-instance only; no default bucket or singleton.

---

## 1. Complete worked project

Producer AND consumer via the messaging.Driver, with actuator + otel + governance composed.
File tree:

```
demo/
├── go.mod
├── main.go
├── messaging.go
└── conf/
    ├── app.properties
    └── governance.yaml
```

**go.mod** (deps that matter):

```
require (
    github.com/nats-io/nats.go    v1.38.0
    go-spring.org/spring          v1.3.x
    go-spring.org/starter-nats    latest
    go-spring.org/starter-actuator latest   // optional: probes + /metrics mount
    go-spring.org/starter-otel     latest   // optional: real trace/metric export
)
```

**main.go**:

```go
package main

import (
    "demo/messaging"

    "go-spring.org/spring/gs"
    _ "go-spring.org/starter-actuator"
    _ "go-spring.org/starter-nats"
    _ "go-spring.org/starter-otel"
)

func main() { gs.Run() }
```

**messaging.go** — driver-based producer and consumer on one connection:

```go
package messaging

import (
    "context"
    "time"

    "go-spring.org/cloud/messaging"
    "go-spring.org/log"
    "go-spring.org/spring/gs"
)

func init() {
    // The starter already registers one messaging.Driver bean per NATS
    // connection, under the connection's name — inject it by name, no manual
    // registration needed. (Building one by hand with StarterNats.NewDriver
    // would collide with the auto-registered bean.)
    gs.Provide(newConsumer).Export(gs.As[gs.Rooter]())
}

type Consumer struct {
    Sub messaging.Subscriber `autowire:"?"`
}

func newConsumer(drv messaging.Driver) *Consumer {
    sub, err := drv.NewSubscriber(context.Background(), "orders.created", "workers")
    if err != nil {
        panic(err)
    }
    return &Consumer{Sub: sub}
}

func (c *Consumer) Init(ctx context.Context) error {
    return c.Sub.Subscribe(ctx, func(ctx context.Context, m *messaging.Message) error {
        log.Info(ctx, log.TagAppDef, "order received", log.String("payload", string(m.Payload)), log.Any("traceparent", m.Headers["traceparent"]))
        return nil // error return → Recover error path
    })
}
```

Publish from anywhere (HTTP handler, cron, outbox drainer):

```go
pub, _ := driver.NewPublisher(ctx, "orders.created")
defer pub.Close()
err := pub.Publish(ctx, &messaging.Message{
    Payload: []byte(`{"id":42}`),
    Headers: map[string]string{"tenant": "acme"},
})
```

**conf/app.properties** — the complete commented surface:

```properties
spring.messaging.main.backend=nats

# --- nats (multi-instance: each spring.messaging.<name> = one direction bean) ---
spring.messaging.main.url=nats://127.0.0.1:4222
spring.messaging.main.name=orders-service        # feeds governance label + server-side conn name
# spring.messaging.main.max-reconnects=-1        # -1 = unlimited (default 60)
# spring.messaging.main.reconnect-wait=2s
# spring.messaging.main.connect-timeout=5s
# auth (mutually orthogonal styles, pick one):
# spring.messaging.main.username=... / password=...
# spring.messaging.main.token=...
# spring.messaging.main.creds-file=/etc/nats/app.creds
# spring.messaging.main.nkey-file=/etc/nats/app.nk
# TLS: spring.messaging.main.tls.enabled=true + ca-file/cert-file/key-file/...

# --- actuator (probes + metrics mount) ----------------------------------------
spring.actuator.addr=:9370

# --- observability (starter-otel) ---------------------------------------------
spring.observability.service-name=demo
spring.observability.trace.exporter=otlp-grpc
spring.observability.trace.endpoint=127.0.0.1:4317
spring.observability.trace.insecure=true
spring.observability.metrics.exporter=prometheus
spring.observability.metrics.port=0        # /metrics via actuator only

# --- governance (runtime resilience) -------------------------------------------
# (the file source is wired in source.go; no property key)
```

**conf/governance.yaml** (drills in §4 use this):

```yaml
spring:
  governance:
    driver: default
    resilience:
      nats:                 # matches the ResourceLabel scheme, see §4.3
        rate-limit: 100
        breaker:
          error-threshold: 5
```

**Broker + verify**:

```bash
docker run -d --name nats -p 127.0.0.1:4222:4222 nats:2.10 -js
go run .                                   # driver subscribe, then publish
curl -i :9370/healthz                      # actuator liveness
curl -s :9370/metrics | grep -i nats
```

---

## 2. Assembly & timing

### 2.1 Bean lifecycle timeline

```
import starter-nats
  └─ gs.Module(gs.OnProperty("spring.messaging"))              [starter.go:35]
gs.Run()
  ├─ conf.BindByBackend("${spring.messaging}", "nats") — every entry is an instance
  │             (value tags; url expr-validated ≠ "")
  ├─ per entry name: Provide(newConn, IndexArg(1,ValueArg(name)), IndexArg(2,ValueArg(c)))
  │             .Name(name).Destroy((*Publisher).Close).Caller(1)
  ├─ newConn: Driver bean, selected per entry by ${spring.messaging.<name>.driver}
  │     ("?" = by type when present; set = by bean name — naming a missing bean fails startup);
  │     falls back to bundled DefaultDriver when none is
  │           present) → CreateConn(ctx, name, ConnConfig, center)
  │           (nats.Connect — FAIL-FAST probe; a broker that is down aborts boot)
  ├─ CreateConn: dials and returns the raw *nats.Conn; the Publisher then assembles its
  │           publish chain over it — identity + governance (the `nats:<url>` service label;
  │           center.ExecutorFor → inj.WrapClientExecutor(mgr.ExecutorFor("nats", service)))
  ├─ newPublisher: receives the injected *governance.Runtime — the container's sole injection
  │           point, holding the resilience/fault/loadbalance authorities; nothing patches the
  │           connection afterwards
  ├─ if ping: startup connectivity check on the bare client (IsConnected); failure destroys the bean
  │           [driver.go:197-202]
  ├─ Run / readiness
  └─ SIGTERM: (*Publisher).Close = innerConn.Release(true): exec.Close() then Drain
              — in-flight subscriptions finish, then the socket closes
```

Fail-fast: `nats.Connect` performs the initial dial synchronously; wrong URL/auth/broker-down
exits boot with `failed to connect nats: <url>` [driver.go:132-136]. After boot, disconnects
are logged (`nats disconnected` Warn) and the client auto-reconnects [driver.go:88-97] —
`IsConnected()` on the connection reports the live state.

### 2.2 One publish, layer by layer

`pub.Publish(ctx, msg)` [messaging.go]:

1. Envelope → `nats.Msg{Subject, Data, Header}`; `messaging.Message.Key` rides the
   reserved `x-msg-key` header (restored into `Key` on consume; never leaks into
   `Headers`) [messaging.go]. Empty header map → nil header.
2. Load-test marker: `prop.Inject(ctx, …)` stamps the marker (canonical
   `X-Traffic: loadtest`); it is a no-op outside load-test traffic.
3. The driver DECLARES the publish's identity and runs it through the connection's
   guarded chain (`chain.Run`): the executor opens the producer span (parented on the
   caller's active span), injects the W3C `traceparent` from the attempt ctx into
   `nm.Header`, records the call/attempt durations and writes the access log.
4. Raw `conn.PublishMsg` (async buffered write — returns before broker ack; use Flush
   for confirmation). The executor wraps this same wire call, so the message is counted
   exactly once.

### 2.3 One consume, layer by layer

`sub.Subscribe(handler)` [messaging.go]: the handler is wrapped in `messaging.Recover`
(panic → error path, not SDK-goroutine crash), then the driver subscribes through the
Conn's internal consume seam (empty group = plain subscription, non-empty = queue group /
competing consumers). Per message:

1. The upstream W3C `traceparent` is extracted into a fresh ctx, the consume's identity
   is declared, and the message runs through the connection's inbound handle
   (observe → admission → fault → handler), which opens the consumer span (child of the
   producer span), records the durations and writes the access log.
2. `X-Traffic` is re-materialised into ctx as the load-test marker.
3. `fromNatsMsg` flattens multi-valued headers to their first value.

Core NATS delivery is at-most-once and fire-and-forget: there is no ack, nack or
redelivery, so a governance refusal at the inbound handle can only drop the message.
That is what happens, and the drop is logged at Warn with the refusal verdict — it is
not reported as a handler failure.

### 2.4 What is and is NOT protected

The messaging Driver is the only governed and instrumented path:

- **Publish** runs the outbound chain (observe → rate limit/breaker → fault).
- **Consume** runs the inbound handle (observe → admission → fault → handler); a refusal
  drops the message and is logged (see §2.3).

The raw `*nats.Conn` is package-private: the Publisher and Consumer are the only
entries, so nothing in the application can bypass the chain. Limiter/breaker state
is scoped per connection (`nats:<url>`), so all subjects on one connection share it.

---

## 3. Per-key behavior reference

All keys live under `spring.messaging.<name>.*`. Each entry is an instance; its `backend` value selects the implementation.
The `tls` group key binds a nested shared struct — its sub-keys belong to security, not this
starter.

| Key | Type | Default | Behavior / interactions | Misconfiguration consequence |
|-----|------|---------|-------------------------|------------------------------|
| `backend` | string | — | **Required**; must be `nats`. Selects the implementation. | — |
| `driver` | string | `?` | Driver bean name. `?` injects the by-type Driver bean when one exists (company `Driver` or bundled `DefaultDriver`); a name injects that bean and fails startup if absent. | Unknown bean name → boot error. |
| `url` | string | — | **Required** (`expr:"$ != ''"` [config.go:31]); comma-separated server list handed to `nats.Connect`. | Missing/empty → bind error at boot. |
| `name` | string | "" | Connection name reported to the server (not part of the governance label, which is `nats:<url>`) [driver.go:77]. | Empty name still works. |
| `username` / `password` | string | "" | Both set → `nats.UserInfo`. Orthogonal to other auth styles [driver.go:103-105]. | Username without password → empty password sent. |
| `token` | string | "" | → `nats.Token` [driver.go:106-108]. | Combined with username → last-applied nats option wins (NATS-defined). |
| `creds-file` | string | "" | JWT+nkey seed file → `nats.UserCredentials` [driver.go:109-111]. | Bad path → connect fails at boot. |
| `nkey-file` | string | "" | nkey seed → `nats.NkeyOptionFromSeed`; load failure is explained and fails boot [driver.go:112-118]. | Bad seed file → boot error. |
| `tls` | group | off | `tls.enabled=true` → `security.BuildClient()` → `nats.Secure`; BuildClient()==nil → bare `nats.Secure()` [driver.go:119-131]. ⚠ `BuildClient()` not `BuildServer()` — same client-TLS posture as other client starters. Sub-keys: `enabled`/`ca-file`/`cert-file`/`key-file`/`insecure-skip-verify`/`server-name` (security's tags). | TLS mismatch → connect error at boot. |
| `max-reconnects` | int | 60 | → `nats.MaxReconnects`; -1 = unlimited [driver.go:78]. | -1 with dead broker → reconnect loop forever (by design). |
| `reconnect-wait` | duration | 2s | Delay between reconnect attempts [driver.go:79]. | Too low → busy reconnect against a down cluster. |
| `connect-timeout` | duration | 5s | Bounds the **initial dial only** [driver.go:80]. | Too low → spurious boot failures on slow networks. |
| `ping` | bool | false | Opt-in startup probe: the raw client's `IsConnected()` is checked once and the boot fails on an unreachable broker; off by default so a broker that is not up yet only surfaces on first publish [driver.go:197-202]. | Expecting fail-fast without setting it → boot "succeeds", first publish fails. |
| `governance.timeout` | duration | `""` | Static call timeout for **publishes and requests**, used only when no pushed rule names one. Nested under `governance` because `connect-timeout` above is the NATS dial option. | — |
| `governance.connect-timeout` | duration | `""` | Static per-attempt connection-establishment budget for publishes/requests. | — |
| `governance.retry.*` | block | none | Static retry schedule for publishes/requests. Absent = exactly once: a publish is not idempotent. | Declaring it duplicates messages. |

Publish governance runs the outbound chain (observe → rate limit/breaker → fault). Consume runs the inbound handle (observe → admission → fault → handler): delivery is at-most-once with no ack/nack, so a refusal drops the message (logged at Warn).

Grep reconciliation: the 14 distinct `value:` tags in this starter's Go files are exactly
`url`, `name`, `username`, `password`, `token`, `creds-file`, `nkey-file`, `tls`,
`max-reconnects`, `reconnect-wait`, `connect-timeout`
(as `${enabled:=false}`), `ping`, and the optional `driver` selector
— all tabled above; no extras either way.

---

## 4. Verification & fault drills

### 4.1 Broker-down fail-fast

```bash
docker stop nats
go run .          # boot aborts: "failed to connect nats: nats://127.0.0.1:4222"
```

And after boot: `docker stop nats` → Warn `nats disconnected`, app stays up,
`IsConnected()` reports false; restart the broker → Info `nats reconnected to ...` [driver.go:88-97].

### 4.2 The guarded path

With governance on and a tight rate limit (§1 governance.yaml):

- `pub.Publish(ctx, msg)` in a hot loop → rejects with `resilience.ErrRateLimited`
  once the burst is spent, and the rejected call never reaches the socket
  [resilience_test.go:53-65].
- Breaker drill: make publishes fail (stop broker after boot) until `error-threshold`
  trips → subsequent guarded calls return `ErrCircuitOpen` without invoking the publish
  [resilience_test.go:69-84].

### 4.3 Governance label check

The executor service is `nats:<url>` [client.go:89]. Scope your governance.yaml
rules to `nats:orders-service` (or a prefix) so the policy lands on exactly
this connection. Verify: wrapped-executor rejections emit a span + counter named by the
resilience-observe bridge (`system="nats"`) [publisher.go:179-181] — grep traces/metrics for
`nats` after a drill.

### 4.4 Message round-trip incl. driver mapping survival

Publish an envelope with `Payload` + `Headers{"tenant":"acme"}`; in the consumer assert:

- `m.Payload` survives byte-for-byte.
- `m.Headers["tenant"]` survives (string→nats.Header→string).
- `m.Headers["traceparent"]` present when tracing is live (injected by §2.2 step 4).
- `m.Key` round-trips via the reserved `x-msg-key` header (not visible in `m.Headers`).
- Multi-value headers: only the first value survives (single-valued envelope).

### 4.5 Metrics / span / log reads

- Access log: one structured record per declared publish/consume, written by the resilience
  emitter under the `nats`/`access` tag (level `brief` default; `detailed` adds payload bytes
  up to `maxArgBytes`). Failure → Warn; a success with a subject → Debug; a success without → Info.
- Metrics: `messaging.client.operation.duration` (call-level) and
  `messaging.client.attempt.duration` (per attempt) histograms plus the
  `messaging.client.active_requests` gauge, labelled `messaging.system="nats"`,
  `messaging.operation`, `status` — the subject stays a span/log detail and never a label;
  `resilience.client.calls` counts every call. Read via `curl -s :9370/metrics | grep -i nats`.
- Spans: one span per publish/consume, named `publish` / `consume`, carrying
  `messaging.system` / `messaging.operation` / `messaging.destination.name`, linked via the
  W3C header; [example-otel/](example-otel/) ships the full Jaeger check
  (`http://127.0.0.1:16686/api/traces?service=...`).
- Connection events: the `messaging.client.connection.state_changes` counter (kept in the
  starter, driven by the NATS client's own callbacks) plus async error / disconnect /
  reconnect / close lines under log tag `app_def` [driver.go:81-102].
- Shutdown: Drain lets in-flight subscriptions finish; `exec.Close()`'s error is
  returned (after Drain) to the destroy hook [client.go:105-113].

---

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---------|--------------|-----|
| Boot aborts `failed to connect nats` | broker down / wrong `url` / auth rejected (fail-fast first dial) [driver.go:132-136] | Start broker (`docker run ... nats:2.10 -js`), fix `url`/auth. |
| Guarded calls suddenly fail with sentinel errors | rate limit exhausted or breaker open — by design [publisher.go:187-192] | Check governance.yaml policy; breaker recovers after cool-down. |
| Missing 2nd header value | driver flattens multi-value headers to the first value (single-valued envelope) | Carry the extra values in the payload. |
| Reconnect storm in logs | `reconnect-wait` too low with dead cluster | Raise it; reconnect is the client's reliability mechanism. |

## 6. Design Health

| Metric | Value |
|--------|-------|
| Config keys | 14 starter-local value tags (+ tls group sub-keys in security) |
| Required | 1 (`url`) |
| Quickstart external deps | 1 (nats; collector optional for observability) |
| "Watch out" entries | 4 |

Design suspects (audit ledger):

- **The messaging Driver is the only governed/instrumented path**; the raw connection is
  package-private, so there is no ungoverned entry point.
- **Open**: multi-value headers are flattened to their first value; consumer admission is
  inert on core NATS because delivery has no ack/nack (a refusal could only drop the
  message).
