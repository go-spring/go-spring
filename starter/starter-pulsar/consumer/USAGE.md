# starter-pulsar consumer — Usage Reference

Detailed reference for the inbound Pulsar starter. Overview:
[README.md](README.md). Outbound side: [../producer](../producer).
Connection keys, TLS and message mapping are shared with the producer through
[../common](../common).

**Activation**: importing the package and declaring at least one
`spring.messaging.consumer.<name>` property. The module is
`gs.Module(gs.OnProperty("spring.messaging.consumer"))`; only entries whose
`backend` is `pulsar` are claimed. Each entry becomes one `gs.Server`. Each
instance also registers a readiness/startup health indicator (named
`pulsar-consumer:<name>`) by default; `health=false` opts out.

## 1. Bean lifecycle

```
import _ "go-spring.org/starter-pulsar/consumer"
  └─ gs.Module(OnProperty("spring.messaging.consumer")) fires
        └─ conf.BindByBackend("${spring.messaging.consumer}", "pulsar")
              └─ Provide(NewConsumer, IndexArg name/config/driver/middleware)
                   .Name("messaging.consumer." + name).As[gs.Server]()

NewConsumer
  1. bundled DefaultDriver bean, registered unconditionally — the entry's `driver` key selects it or a company bean by name
  2. d.CreateConsumerClient: ClientOptions (timeouts, auth, TLS) + pulsar.NewClient
  3. common.Probe when ping=true; a failed probe closes the just-built client
     and fails boot
  4. build the inbound handle (observe → admission → handler); wrap the single
     application handler with recover + optional middleware

Run  — after the readiness signal, subscribes every topic under the shared
       subscription with one receive loop per topic, then blocks until ctx is
       cancelled or Stop is called. Run only starts and blocks; the once-guarded cleanup belongs to Stop: cancel the loops, wait for them, close every consumer and the
       client; Stop is therefore idempotent and returns nil.
```

## 2. Delivery semantics

Each receive loop blocks on `Consumer.Receive(ctx)` and handles one message at a
time:

1. The traffic propagator restores the load-test marker; the W3C trace context
   is extracted from the message properties.
2. The delivery runs through the inbound handle: observe → admission (rate
   limit / bulkhead / fault) → handler.
3. Success acks. A governance refusal or a handler error nacks; the starter
   always creates a shared subscription (`pulsar.Shared`) and exposes no
   subscription type, redelivery policy or DeadLetterPolicy configuration, so
   a nacked message is redelivered after the SDK's default negative-ack
   redelivery delay (1 minute). Bound retries or handle dead letters inside the
   handler (e.g. `messaging.Retry` / `messaging.DeadLetter`) or use the raw
   client.

The message mapping preserves Key, Payload, Headers and PublishTime; the topic
the message came from is passed to the handler as the topic.

All configured topics are subscribed under the required `group` as a shared
subscription (competing consumers); a broadcast/exclusive subscription is not
modelled.

## 3. Configuration keys

All keys live under `spring.messaging.consumer.<name>.`.

### 3.1 Connection and probe

| Key | Type | Default | Behavior |
|---|---|---|---|
| `backend` | string | — | **Required**, must be `pulsar`. |
| `driver` | string | "" | Driver bean name for this entry. Empty inherits `spring.pulsar.consumer.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. |
| `spring.pulsar.consumer.default-driver` | string | "" | Family-level key on this implementation's own root, isolated from the shared `spring.messaging.consumer` table (no reserved instance name): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. Typo → the first entry that inherits it fails at boot. |
| `url` | string | — | **Required**; Pulsar service URL, e.g. `pulsar://127.0.0.1:6650`. |
| `operation-timeout` | duration | `30s` | Timeout for subscribing and looking up topics. |
| `connection-timeout` | duration | `5s` | TCP connection budget. |
| `token` | string | "" | JWT token, or a token file path when `token-from-file=true`; must be non-empty when `token-from-file=true`. |
| `token-from-file` | bool | false | Interpret `token` as a file path; binding fails when `token` is empty. |
| `ping` | bool | false | Startup connectivity check: look up `health-check-topic` after the driver returns; failure closes the client and fails boot. |
| `health-check-topic` | string | `persistent://public/default/__health_check` | Topic used by both the startup probe and the runtime health probe. |
| `health` | bool | true | Contribute a readiness/startup indicator (`pulsar-consumer:<name>`, probe = `(*Consumer).Ping`). |

Config binding calls `ConnConfig.Validate()`: `token-from-file=true` with an
empty `token`, or only one of `tls-cert-file`/`tls-key-file` set, fails at
binding time.

### 3.2 TLS

| Key | Type | Default | Behavior |
|---|---|---|---|
| `tls-trust-certs-file` | string | "" | PEM bundle of trusted CA certificates. |
| `tls-cert-file` / `tls-key-file` | string | "" | mTLS client certificate pair, must be set together (a one-sided pair fails at binding); when both are set they are also wired as a TLS authentication provider. |
| `tls-allow-insecure` | bool | false | Disable server certificate verification (never in production). |
| `tls-validate-hostname` | bool | false | Verify the broker hostname against the certificate. |

### 3.3 Consumer identity

| Key | Type | Default | Behavior |
|---|---|---|---|
| `group` | string | — | **Required**; Pulsar subscription name applied to every topic (shared subscription, competing consumers). |
| `topics` | list | — | **Required** (at least one); every topic is subscribed under the group, and the handler receives the originating topic. |

## 4. Governance and observability

- The service label is `pulsar:<url redacted by RedactURL>`. All consumer
  instances over the same URL share limiter/breaker state.
- Each delivery declares the operation (`messaging.system=pulsar`,
  `messaging.operation=process`, topic as detail) and runs under the inbound
  handle, which emits the span, duration metrics, active-request gauge and the
  access log.
- The access log tag is `pulsar.access`.

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---|---|---|
| Boot fails `pulsar broker probe failed` | Unreachable broker or bad auth/TLS | Fix connectivity or credentials; the probe runs only with `ping=true`. |
| Messages redelivered repeatedly | Handler keeps failing or admission keeps refusing | Fix the handler; tune limits; the starter exposes no subscription redelivery/dead-letter policy (Nack redelivers after the SDK default ~1 minute), so bound poison messages inside the handler (e.g. `messaging.Retry` / `messaging.DeadLetter`). |
| No messages despite a running app | App never signalled readiness, or `topics` mismatch | Run `Run` only after the readiness signal; check the topic names. |
| No traces/metrics | `starter-otel` not imported | The inbound handle rides the OTel globals. |

## 6. Design Notes

- Each instance registers a health indicator by default (`health=true`): name
  `pulsar-consumer:<name>`, probe over `(*Consumer).Ping`. The SDK has no
  connection ping, so Ping performs a partitioned-topic metadata lookup of
  `health-check-topic` (a broker round trip), bounded by the caller's context
  (one second when no deadline is supplied). The readiness + startup groups
  come from the collector default (never liveness).
- The client is package-private: the Consumer is the only entry.
- A custom `Driver` replaces only consumer client assembly; governance stays one
  step up, in the Consumer bean.
