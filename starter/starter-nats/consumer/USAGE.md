# starter-nats consumer — Usage Reference

Detailed reference for the inbound NATS starter. Overview:
[README.md](README.md). Outbound side: [../producer](../producer).
Connection keys, TLS and message mapping are shared with the producer through
[../common](../common).

**Activation**: importing the package and declaring at least one
`spring.messaging.consumer.<name>` property. The module is
`gs.Module(gs.OnProperty("spring.messaging.consumer"))`; only entries whose
`backend` is `nats` are claimed. Each entry becomes one `gs.Server`. Each
instance also registers a readiness/startup health indicator (named
`nats-consumer:<name>`) by default; `health=false` opts out.

## 1. Bean lifecycle

```
import _ "go-spring.org/starter-nats/consumer"
  └─ gs.Module(OnProperty("spring.messaging.consumer")) fires
        └─ conf.BindByBackend("${spring.messaging.consumer}", "nats")
              └─ Provide(newConsumer, IndexArg name/config/driver/middleware)
                   .Name(name).As[gs.Server]()

newConsumer
  1. bundled DefaultDriver bean, registered unconditionally — the entry's `driver` key selects it or a company bean by name
  2. d.CreateConsumerConn: reconnect/timeout handlers, auth, TLS, nats.Connect
  3. common.CheckStartupConnectivity when ping=true; failure drains the
     connection and fails boot
  4. build the inbound handle (observe → admission → handler); wrap the single
     application handler with recover + optional middleware

Run  — after the readiness signal, QueueSubscribe every topic with the group,
       then block until ctx is cancelled or Stop is called. Run only starts and blocks; the once-guarded cleanup belongs to Stop: cancel the wait, unsubscribe every topic and
       drain the connection; Stop is therefore idempotent and returns the drain
       error.
```

## 2. Delivery semantics

Every message is delivered synchronously on the nats.go callback:

1. The trace context is extracted from the message headers; the traffic
   propagator restores the load-test marker.
2. The delivery runs through the inbound handle: observe → admission (rate
   limit / bulkhead / fault) → handler.
3. Core NATS has **no application-level nack**. A governance refusal is logged
   as a warning and the message is dropped; a handler error is logged as an
   error and the message is not redelivered. Bounding retries (or a dead-letter
   path) is the handler's job.

The message mapping preserves Key, Payload and Headers; the ordering key rides
the reserved `x-msg-key` header and is lifted back into `Message.Key`. The
subject the message came from is passed to the handler as the topic.

All configured topics are subscribed under the required `group` (queue group,
competing consumers); a plain broadcast subscription is not modelled.

## 3. Configuration keys

All keys live under `spring.messaging.consumer.<name>.`.

### 3.1 Connection and probe

| Key | Type | Default | Behavior |
|---|---|---|---|
| `backend` | string | — | **Required**, must be `nats`. |
| `driver` | string | "" | Driver bean name for this entry. Empty inherits `spring.nats.consumer.default-driver`; when that is empty too, the single `Driver` bean in the container — fine while the bundled `DefaultDriver` is the only one; once the application registers its own `Driver`, an empty key is an ambiguity error, so name the bean to use. |
| `spring.nats.consumer.default-driver` | string | "" | Family-level key on this implementation's own root, isolated from the shared `spring.messaging.consumer` table (no reserved instance name): the Driver bean every entry with an empty `driver` is built through. Set it once in the organization's baseline instead of on every entry; an entry's own `driver` overrides. Typo → the first entry that inherits it fails at boot. |
| `url` | string | — | **Required**; server URL, comma-separated for multiple servers. |
| `name` | string | "" | Connection name reported to the server. |
| `username` / `password` / `token` | string | "" | Auth alternatives. |
| `creds-file` / `nkey-file` | string | "" | NATS 2.x credentials / nkey seed. |
| `max-reconnects` | int | 60 | `-1` means unlimited. |
| `reconnect-wait` | duration | `2s` | Delay between reconnect attempts. |
| `connect-timeout` | duration | `5s` | Initial dial budget. |
| `ping` | bool | false | Startup connectivity check: one flush round trip after the driver returns, bounded by `ping-timeout`; failure drains the connection and fails boot. |
| `ping-timeout` | duration | `1500ms` | Budget of the one startup round trip. |
| `health` | bool | true | Contribute a readiness/startup indicator (`nats-consumer:<name>`, probe = `(*Consumer).Ping`). |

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
| `group` | string | — | **Required**; queue group applied to every subject (competing consumers). |
| `topics` | list | — | **Required** (at least one); every subject is subscribed under the group, and the handler receives the originating subject. |

## 4. Governance and observability

- The service label is `nats:<url>` — exactly the `url` string. All consumer
  instances over the same server list share limiter/breaker state.
- Each delivery declares the operation (`messaging.system=nats`,
  `messaging.operation=process`, subject as detail) and runs under the inbound
  handle, which emits the span, duration metrics, active-request gauge and the
  access log.
- The access log tag is `nats.access`.
- A custom Driver sets `Observe` on `DefaultDriver` to replace the
  direction-scoped OTel observer; otherwise the starter creates one for the
  `go-spring.org/starter-nats/consumer` scope.

## 5. Troubleshooting

| Symptom | Likely cause | Fix |
|---|---|---|
| Boot fails `startup connectivity check failed` | Unreachable server or bad auth/TLS | Fix connectivity or credentials; the check runs only with `ping=true`. |
| Messages dropped with a governance warning | Admission refused the delivery | Core NATS cannot nack; tune limits or accept the drop. |
| Handler failures never redelivered | Core NATS has no nack | Build retry/dead-letter inside the handler. |
| No traces/metrics | `starter-otel` not imported | The inbound handle and connection-state counter ride the OTel globals. |

## 6. Design Notes

- Each instance registers a health indicator by default (`health=true`): name
  `nats-consumer:<name>`, probe over `(*Consumer).Ping` (a flush round trip),
  readiness + startup groups via the collector default (never liveness).
- The raw connection is package-private: the Consumer is the only entry.
- A custom `Driver` replaces only consumer connection assembly; governance
  stays one step up, in the Consumer bean.
